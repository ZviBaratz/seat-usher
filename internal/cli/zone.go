package cli

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// zoneVariable names the zone times of day are printed in.
const zoneVariable = "TZ"

// Seconds in the units a zone's offset is written in.
const (
	secondsPerMinute = 60
	secondsPerHour   = 60 * secondsPerMinute
)

// fixedZonePattern is a zone written as a name and an offset with no daylight-saving rule, such as
// `XXX-3`: the name, then how many hours (and minutes, and seconds) to add to local time to reach
// UTC.
var fixedZonePattern = regexp.MustCompile(`^([A-Za-z]{3,}|<[A-Za-z0-9+-]+>)([+-]?)([0-9]{1,2})(?::([0-9]{2}))?(?::([0-9]{2}))?$`)

// zoneFrom is the zone a caller's times of day are printed in.
//
// An unset TZ is the machine's own zone and an empty one is UTC, as in the C library. A zone is
// read by name first, and then as a name and a fixed offset. A zone written with its own
// daylight-saving rule is not read, and prints as UTC.
func zoneFrom(lookup tuning.Lookup) *time.Location {
	text, isSet := lookup(zoneVariable)
	if !isSet {
		return time.Local
	}
	if text == "" {
		return time.UTC
	}
	if zone, err := time.LoadLocation(strings.TrimPrefix(text, ":")); err == nil {
		return zone
	}
	parts := fixedZonePattern.FindStringSubmatch(text)
	if parts == nil {
		return time.UTC
	}
	seconds := 0
	for index, unit := range []int{secondsPerHour, secondsPerMinute, 1} {
		if digits := parts[3+index]; digits != "" {
			// The pattern admits digits only, so the text is a number.
			amount, _ := strconv.Atoi(digits)
			seconds += amount * unit
		}
	}
	// The offset is what to add to local time to reach UTC, so a zone east of UTC is written with
	// a minus sign.
	if parts[2] != "-" {
		seconds = -seconds
	}
	return time.FixedZone(strings.Trim(parts[1], "<>"), seconds)
}
