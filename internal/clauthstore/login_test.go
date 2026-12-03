package clauthstore

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

const measuredCache = `{"five_hour":{"utilization":0.0}}`

// A directory under profiles/ is not a profile: clauth leaves runtime directories behind under a
// name it no longer registers.
func TestHasCredentialTestsOnlyThatTheFileExists(t *testing.T) {
	home := reference.NewHome(t)
	store := Store{Root: home.ClauthRoot()}
	home.AddProfile(t, "a1", measuredCache)
	home.AddProfileWithoutCredential(t, "ghost", reference.NoUsageCache)
	home.AddProfileWithoutCredential(t, "dangling", reference.NoUsageCache)
	danglingLink := filepath.Join(home.ProfileDir("dangling"), credentialFile)
	if err := os.Symlink(filepath.Join(home.Dir, "no-such-target"), danglingLink); err != nil {
		t.Fatalf("creating a dangling credential link: %v", err)
	}

	if !store.HasCredential("a1") {
		t.Error("a registered profile has no credential")
	}
	if store.HasCredential("ghost") {
		t.Error("a profile directory with no credential file has a credential")
	}
	if store.HasCredential("never-made") {
		t.Error("a name with no directory has a credential")
	}
	if !store.HasCredential("dangling") {
		t.Error("a credential link whose target is missing does not count, and the picker counts it")
	}
}

func TestIsDisabledReadsTheProfilesOwnConfig(t *testing.T) {
	rows := []struct {
		name   string
		config string
		want   bool
	}{
		{"disabled = true", "disabled = true\n", true},
		{"indented, no spaces round the sign", "  disabled=true\n", true},
		{"after other keys", "label = \"x\"\ndisabled = true\n", true},
		{"a carriage return before the line end", "disabled = true\r\n", true},
		{"a commented-out template line", "# disabled = true\n", false},
		{"disabled = false", "disabled = false\n", false},
		{"another key that ends in disabled", "not_disabled = true\n", false},
		// The pattern is not anchored at its end, as the picker's is not.
		{"text after true", "disabled = truest\n", true},
		{"an empty config", "", false},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			home := reference.NewHome(t)
			home.AddProfile(t, "a1", measuredCache)
			home.WriteProfileConfig(t, "a1", row.config)
			if got := (Store{Root: home.ClauthRoot()}).IsDisabled("a1"); got != row.want {
				t.Errorf("IsDisabled = %v, want %v", got, row.want)
			}
		})
	}
	t.Run("no config marks nothing", func(t *testing.T) {
		home := reference.NewHome(t)
		home.AddProfile(t, "a1", measuredCache)
		if (Store{Root: home.ClauthRoot()}).IsDisabled("a1") {
			t.Error("a profile with no config is disabled")
		}
	})
}

// The quarantine rows of the picker's table: a well-formed list excludes its members, and a list
// that cannot be trusted excludes nobody.
func TestReadQuarantineTrustsOnlyAnArrayOfNames(t *testing.T) {
	rows := []struct {
		name        string
		profileList string
		wantAsked   bool
		wantNames   []string
	}{
		{"a list across several lines", "auth_broken = [\n  \"a1\",\n]\n", true, []string{"a1"}},
		{"a list on one line", `auth_broken = ["a1", "b2"]` + "\n", true, []string{"a1", "b2"}},
		{"a list after the profiles array", "profiles = [\n  \"a1\",\n  \"a2\",\n]\nauth_broken = [\n  \"a1\",\n]\n", true, []string{"a1"}},
		{"CRLF line ends", "profiles = [\r\n  \"a1\",\r\n]\r\nauth_broken = [\r\n  \"a1\",\r\n]\r\n", true, []string{"a1"}},
		{"no quarantine key at all", "profiles = [\n  \"a1\",\n]\n", true, nil},
		{"an empty list", "auth_broken = []\n", true, nil},
		// `auth_broken = [` with no members, followed by another array, closes on that array's
		// bracket. Unvalidated, every registered name read as quarantined and the pool collapsed.
		{"a runaway span", "auth_broken = [\nprofiles = [\n  \"a1\",\n  \"a2\",\n]\n", false, nil},
		{"a list that never closes", "auth_broken = [\n  \"a1\",\n", false, nil},
		{"a key with no array", "auth_broken = true\n", false, nil},
		{"a member that is not a name", "auth_broken = [\"a 1\"]\n", false, nil},
		// A span cut short inside a member flips quote parity, so the neighbouring assignment lands
		// where a name belongs.
		{"a span cut short inside a member", "auth_broken = [\"a1\nprofiles = [\"b2\"]\n", false, nil},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			home := reference.NewHome(t)
			home.WriteProfileList(t, row.profileList)
			quarantine := Store{Root: home.ClauthRoot()}.ReadQuarantine()
			if quarantine.Asked != row.wantAsked {
				t.Errorf("Asked = %v, want %v", quarantine.Asked, row.wantAsked)
			}
			if !slices.Equal(quarantine.Names, row.wantNames) {
				t.Errorf("Names = %q, want %q", quarantine.Names, row.wantNames)
			}
		})
	}
	t.Run("an absent profile list could not be asked", func(t *testing.T) {
		home := reference.NewHome(t)
		if quarantine := (Store{Root: home.ClauthRoot()}).ReadQuarantine(); quarantine.Asked {
			t.Error("a missing profile list answered the question")
		}
	})
}

func TestQuarantineThatCouldNotBeAskedHoldsNobody(t *testing.T) {
	unasked := Quarantine{Asked: false, Names: []string{"a1"}}
	if unasked.Holds("a1") {
		t.Error("a list that could not be read quarantined a profile")
	}
	asked := Quarantine{Asked: true, Names: []string{"p1"}}
	if !asked.Holds("p1") {
		t.Error("a listed profile is not held")
	}
	if asked.Holds("p10") || asked.Holds("p") {
		t.Error("a name that only resembles a listed one is held")
	}
}

// The login tests run in the picker's order: a credential first, then the disabled flag, then the
// quarantine list.
func TestLoginNamesTheFirstReasonASeatCannotBeUsed(t *testing.T) {
	home := reference.NewHome(t)
	store := Store{Root: home.ClauthRoot()}
	home.AddProfile(t, "usable", measuredCache)
	home.AddProfile(t, "disabled", measuredCache)
	home.WriteProfileConfig(t, "disabled", "disabled = true\n")
	home.AddProfile(t, "broken", measuredCache)
	home.AddProfile(t, "both", measuredCache)
	home.WriteProfileConfig(t, "both", "disabled = true\n")
	home.AddProfileWithoutCredential(t, "ghost", measuredCache)
	home.WriteProfileConfig(t, "ghost", "disabled = true\n")
	home.WriteProfileList(t, `auth_broken = ["broken", "both", "ghost"]`+"\n")
	quarantine := store.ReadQuarantine()

	rows := []struct {
		profile string
		want    LoginState
	}{
		{"usable", LoginUsable},
		{"disabled", LoginDisabled},
		{"broken", LoginAuthBroken},
		{"both", LoginDisabled},
		{"ghost", LoginNoCredential},
	}
	for _, row := range rows {
		if got := store.Login(row.profile, quarantine); got != row.want {
			t.Errorf("Login(%s) = %v, want %v", row.profile, got, row.want)
		}
	}
}
