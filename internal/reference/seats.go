package reference

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Spend blocks, as the picker's own test table writes them.
const (
	// SpendAtLimit is a Team seat that has overrun its spend limit.
	SpendAtLimit = `{"enabled":true,"used":275.23,"limit":275.0}`
	// SpendWithRoom is a Team seat with spend headroom left.
	SpendWithRoom = `{"enabled":true,"used":190.77,"limit":250.0}`
	// SpendOff is the real shape of a Max seat: no spend limit, and a `used` past its own `limit`.
	SpendOff = `{"enabled":false,"used":60.0,"limit":50.0}`
	// NoSpendBlock is a cache that says nothing about spend.
	NoSpendBlock = `null`
)

// FreshFiveHour is a 5h block at 0% that resets far in the future, as a member of a cache object.
const FreshFiveHour = `"five_hour":{"utilization":0.0,"resets_at":"2099-01-01T00:00:00Z"}`

// Durations the fixtures use, in seconds.
const (
	// HealthyFiveHourResetSeconds is when a fixture seat's 5h window resets.
	HealthyFiveHourResetSeconds = 3600
	// HealthyWeekResetSeconds is when a fixture seat's weekly windows reset: two and a half days.
	HealthyWeekResetSeconds = 216000
)

const (
	millisPerSecond      = 1000
	clauthInstantLayout  = "2006-01-02T15:04:05"
	clauthInstantZone    = ".000000+00:00"
	healthyWeekPercent   = "40.0"
	healthyFivePercent   = "5.0"
	defaultFablePercent  = "50.0"
	emptyWeeklyScoped    = "[]"
	fableWindowLabel     = "7d fable"
	maxSeatSpend         = `{"enabled":false,"used":0.0,"currency":"USD"}`
	maxSeatPlan          = `"plan":{"tier":{"Max":20}}`
	usageCacheFileName   = "usage_cache.json"
	credentialFileName   = "credentials.json"
	profilesDirectory    = "profiles"
	profileListFileName  = "profiles.toml"
	profileConfigFile    = "config.toml"
	quarantineListFormat = "auth_broken = [\n  %q,\n]\n"
)

// ISOAfter is the instant `seconds` after nowEpoch, in the shape clauth writes it: UTC, with
// microseconds and a numeric zone. A negative `seconds` is an instant in the past.
func ISOAfter(nowEpoch, seconds int64) string {
	return time.Unix(nowEpoch+seconds, 0).UTC().Format(clauthInstantLayout) + clauthInstantZone
}

// MillisAgo is the epoch-millisecond stamp of the moment `seconds` before nowEpoch.
func MillisAgo(nowEpoch, seconds int64) int64 {
	return (nowEpoch - seconds) * millisPerSecond
}

// Window is one weekly window object: a utilization, and a reset `resetsInSeconds` from now.
func Window(nowEpoch int64, utilization string, resetsInSeconds int64) string {
	return fmt.Sprintf(`{"utilization":%s,"resets_at":%q}`, utilization, ISOAfter(nowEpoch, resetsInSeconds))
}

// FableWindows is a weekly_scoped array holding one `7d fable` window. utilization is JSON text, so
// a test can pass `"x"` for one that cannot be read.
func FableWindows(nowEpoch int64, utilization string, resetsInSeconds int64) string {
	return fmt.Sprintf(`[{"label":%q,"utilization":%s,"resets_at":%q}]`,
		fableWindowLabel, utilization, ISOAfter(nowEpoch, resetsInSeconds))
}

// UndatedFableWindows is a weekly_scoped array holding one `7d fable` window with no reset.
func UndatedFableWindows(utilization string) string {
	return fmt.Sprintf(`[{"label":%q,"utilization":%s}]`, fableWindowLabel, utilization)
}

// TeamSeat describes a seat with a 5h window, as the picker's table builds its gate fixtures. Every
// empty field takes the healthy default named beside it.
type TeamSeat struct {
	// FiveHourUtilization is JSON text. Default: 5.0.
	FiveHourUtilization string
	// WeeklyScoped is the per-model windows array. Default: an empty array.
	WeeklyScoped string
	// Spend is the spend block. Default: null.
	Spend string
	// SevenDay is the aggregate weekly block. Default: 40% used, resetting in two and a half days.
	SevenDay string
	// OmitFetchedAt leaves the fetch stamp out; otherwise it is FetchedSecondsAgo before now.
	OmitFetchedAt     bool
	FetchedSecondsAgo int64
	// PlanTier is the plan block's tier, as JSON text. Default: no plan block at all.
	PlanTier string
}

// Cache is the seat's usage cache as JSON.
func (s TeamSeat) Cache(nowEpoch int64) string {
	fiveHourUtilization := orDefault(s.FiveHourUtilization, healthyFivePercent)
	sevenDay := s.SevenDay
	if sevenDay == "" {
		sevenDay = Window(nowEpoch, healthyWeekPercent, HealthyWeekResetSeconds)
	}
	fiveHour := Window(nowEpoch, fiveHourUtilization, HealthyFiveHourResetSeconds)
	return fmt.Sprintf(`{"five_hour":%s%s,"seven_day":%s,"weekly_scoped":%s,"spend":%s%s}`,
		fiveHour,
		fetchedAtMember(nowEpoch, s.OmitFetchedAt, s.FetchedSecondsAgo),
		sevenDay,
		orDefault(s.WeeklyScoped, emptyWeeklyScoped),
		orDefault(s.Spend, NoSpendBlock),
		planMember(s.PlanTier))
}

// MaxSeat describes a seat on a plan with no 5h limit, in the shape measured on real Max seats: a
// fetch stamp, the week, a `7d fable` window, spend disabled, and no five_hour block at all.
type MaxSeat struct {
	// Week is the aggregate week's utilization, as JSON text.
	Week string
	// FableWeek is the `7d fable` window's utilization. Default: 50.0.
	FableWeek string
	// OmitFetchedAt leaves the fetch stamp out; otherwise it is FetchedSecondsAgo before now.
	OmitFetchedAt     bool
	FetchedSecondsAgo int64
}

// Cache is the seat's usage cache as JSON.
func (s MaxSeat) Cache(nowEpoch int64) string {
	return fmt.Sprintf(`{%s%s,"seven_day":%s,"weekly_scoped":%s,"spend":%s}`,
		maxSeatPlan,
		fetchedAtMember(nowEpoch, s.OmitFetchedAt, s.FetchedSecondsAgo),
		Window(nowEpoch, s.Week, HealthyWeekResetSeconds),
		FableWindows(nowEpoch, orDefault(s.FableWeek, defaultFablePercent), HealthyWeekResetSeconds),
		maxSeatSpend)
}

// ScopedOnlySeatCache is a Max seat whose only weekly window is the `7d fable` one.
func ScopedOnlySeatCache(nowEpoch int64, fableWeek string) string {
	return fmt.Sprintf(`{%s,"fetched_at":%d,"weekly_scoped":%s,"spend":%s}`,
		maxSeatPlan,
		MillisAgo(nowEpoch, 0),
		FableWindows(nowEpoch, fableWeek, HealthyWeekResetSeconds),
		maxSeatSpend)
}

// fetchedAtMember is the `,"fetched_at":N` member of a cache, or nothing when it is left out.
func fetchedAtMember(nowEpoch int64, isOmitted bool, secondsAgo int64) string {
	if isOmitted {
		return ""
	}
	return fmt.Sprintf(`,"fetched_at":%d`, MillisAgo(nowEpoch, secondsAgo))
}

// planMember is the `,"plan":{"tier":T}` member of a cache, or nothing for a cache with no plan block.
func planMember(tier string) string {
	if tier == "" {
		return ""
	}
	return fmt.Sprintf(`,"plan":{"tier":%s}`, tier)
}

// orDefault is value, or fallback when value is empty.
func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// UsageCachePath is where the fixture keeps one seat's usage cache, relative to the fixture HOME.
func UsageCachePath(profile string) string {
	return filepath.Join(clauthRootPath, profilesDirectory, profile, usageCacheFileName)
}

// AddProfileWithoutCredential makes a profile directory that holds a usage cache and no credential:
// the runtime directory clauth leaves behind under a name it no longer registers.
func (h *Home) AddProfileWithoutCredential(t *testing.T, profile, usageCache string) {
	t.Helper()
	if err := os.MkdirAll(h.ProfileDir(profile), fixtureDirectoryMode); err != nil {
		t.Fatalf("creating the profile directory of %s: %v", profile, err)
	}
	if usageCache != NoUsageCache {
		h.WriteFile(t, UsageCachePath(profile), usageCache+"\n")
	}
}

// ReplaceCredentialWithDanglingLink puts a symbolic link whose target does not exist where the
// profile's credential file is: what is left when the file a link pointed at is removed.
func (h *Home) ReplaceCredentialWithDanglingLink(t *testing.T, profile string) {
	t.Helper()
	credential := filepath.Join(h.ProfileDir(profile), credentialFileName)
	if err := os.Remove(credential); err != nil {
		t.Fatalf("removing the credential file of %s: %v", profile, err)
	}
	missingTarget := filepath.Join(h.Dir, "no-such-file")
	if err := os.Symlink(missingTarget, credential); err != nil {
		t.Fatalf("linking the credential of %s to nothing: %v", profile, err)
	}
}

// WriteProfileConfig writes one seat's own clauth config.
func (h *Home) WriteProfileConfig(t *testing.T, profile, config string) {
	t.Helper()
	h.WriteFile(t, filepath.Join(clauthRootPath, profilesDirectory, profile, profileConfigFile), config)
}

// WriteProfileList writes clauth's profile list, the file that carries its quarantine list.
func (h *Home) WriteProfileList(t *testing.T, content string) {
	t.Helper()
	h.WriteFile(t, filepath.Join(clauthRootPath, profileListFileName), content)
}

// Quarantine writes a profile list whose quarantine list names one seat.
func (h *Home) Quarantine(t *testing.T, profile string) {
	t.Helper()
	h.WriteProfileList(t, fmt.Sprintf(quarantineListFormat, profile))
}

// SetCacheAge sets one seat's usage cache to have been modified `seconds` before nowEpoch.
func (h *Home) SetCacheAge(t *testing.T, profile string, nowEpoch, seconds int64) {
	t.Helper()
	h.SetModified(t, UsageCachePath(profile), time.Unix(nowEpoch-seconds, 0))
}
