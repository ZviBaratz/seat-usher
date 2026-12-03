package clauthstore

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// liveSessionFile is the path of one live-session file, relative to the fixture HOME.
func liveSessionFile(name string) string {
	return filepath.Join(".clauth", liveSessionsDirectory, name)
}

// sessionsIn reads the live sessions of a fixture whose live-session files are given by name.
func sessionsIn(t *testing.T, files map[string]string) []LiveSession {
	t.Helper()
	home := reference.NewHome(t)
	for name, content := range files {
		home.WriteFile(t, liveSessionFile(name), content)
	}
	return Store{Root: home.ClauthRoot()}.ReadLiveSessions()
}

// The picker reads every live-session file with one jq program: an object that names a seat and a
// process is a session, and anything else is passed over without losing the rest.
func TestReadLiveSessionsReadsEachValueAsThePickersProgramDoes(t *testing.T) {
	rows := []struct {
		name    string
		content string
		want    []LiveSession
	}{
		{"a session on the profile it started on", `{"pid":4242,"start_profile":"a1"}`,
			[]LiveSession{{Profile: "a1", PIDText: "4242"}}},
		// A session started with a fallback moves between seats, and start_profile is where it began.
		{"the seat it is on now wins", `{"pid":4242,"start_profile":"a1","current_member":"b2"}`,
			[]LiveSession{{Profile: "b2", PIDText: "4242"}}},
		{"a null current member falls back to the start", `{"pid":4242,"start_profile":"a1","current_member":null}`,
			[]LiveSession{{Profile: "a1", PIDText: "4242"}}},
		{"a false current member falls back too", `{"pid":4242,"start_profile":"a1","current_member":false}`,
			[]LiveSession{{Profile: "a1", PIDText: "4242"}}},
		{"a pid written as text is kept as text", `{"pid":"4242","start_profile":"a1"}`,
			[]LiveSession{{Profile: "a1", PIDText: "4242"}}},
		{"several values in one file are several sessions", `{"pid":1,"start_profile":"a1"}` + "\n" + `{"pid":2,"start_profile":"b2"}`,
			[]LiveSession{{Profile: "a1", PIDText: "1"}, {Profile: "b2", PIDText: "2"}}},
		{"no pid is no session", `{"start_profile":"a1"}`, nil},
		{"no seat is no session", `{"pid":4242}`, nil},
		{"a value that is not an object is passed over", `[1,2] "text" 7 {"pid":3,"start_profile":"c3"}`,
			[]LiveSession{{Profile: "c3", PIDText: "3"}}},
		{"a seat that is an object cannot be printed, and only that value is lost",
			`{"pid":1,"start_profile":{"name":"a1"}} {"pid":2,"start_profile":"b2"}`,
			[]LiveSession{{Profile: "b2", PIDText: "2"}}},
		{"an empty file holds no session", "", nil},
	}
	for _, row := range rows {
		got := sessionsIn(t, map[string]string{"s.json": row.content})
		if !reflect.DeepEqual(got, row.want) {
			t.Errorf("%s: sessions = %+v, want %+v", row.name, got, row.want)
		}
	}
}

// The files are read in name order, and only plain `*.json` files that are not hidden are read.
func TestReadLiveSessionsReadsThePlainJSONFilesInNameOrder(t *testing.T) {
	home := reference.NewHome(t)
	home.WriteFile(t, liveSessionFile("b.json"), `{"pid":2,"start_profile":"b2"}`)
	home.WriteFile(t, liveSessionFile("a.json"), `{"pid":1,"start_profile":"a1"}`)
	home.WriteFile(t, liveSessionFile(".hidden.json"), `{"pid":3,"start_profile":"c3"}`)
	home.WriteFile(t, liveSessionFile("notes.txt"), `{"pid":4,"start_profile":"d4"}`)
	// A directory whose name ends in .json is not a file to read.
	home.WriteFile(t, liveSessionFile("directory.json/inner.json"), `{"pid":5,"start_profile":"e5"}`)

	got := Store{Root: home.ClauthRoot()}.ReadLiveSessions()
	want := []LiveSession{{Profile: "a1", PIDText: "1"}, {Profile: "b2", PIDText: "2"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sessions = %+v, want %+v", got, want)
	}
}

// Kept although it looks wrong: the picker's one jq run stops at the first file that is not JSON,
// so the sessions listed in the files after it are not counted.
func TestReadLiveSessionsStopsAtAFileThatIsNotJSON(t *testing.T) {
	got := sessionsIn(t, map[string]string{
		"a.json": `{"pid":1,"start_profile":"a1"}`,
		"b.json": `{"pid":2,"start_profile":"b2"} {"pid":`,
		"c.json": `{"pid":3,"start_profile":"c3"}`,
	})
	want := []LiveSession{{Profile: "a1", PIDText: "1"}, {Profile: "b2", PIDText: "2"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sessions = %+v, want %+v: everything before the broken value and nothing after it", got, want)
	}
}

// No live-sessions directory is an ordinary state: clauth has started nothing yet.
func TestReadLiveSessionsIsEmptyWithoutADirectory(t *testing.T) {
	if got := sessionsIn(t, nil); len(got) != 0 {
		t.Errorf("sessions = %+v with no live-sessions directory, want none", got)
	}
}

// The last resort trusts the status file only for a name, and only when the file is one JSON value.
func TestActiveProfileReadsTheStatusFile(t *testing.T) {
	rows := []struct {
		name    string
		status  string
		want    string
		wantHas bool
	}{
		{"a named profile", `{"active_profile":"a1"}`, "a1", true},
		{"other keys beside it", `{"version":3,"active_profile":"b2","profiles":[]}`, "b2", true},
		{"no active profile", `{"version":3}`, "", false},
		{"a null active profile", `{"active_profile":null}`, "", false},
		{"an empty name", `{"active_profile":""}`, "", false},
		{"a name that is not text", `{"active_profile":7}`, "", false},
		{"a file that is not an object", `["a1"]`, "", false},
		{"a file that is not JSON", `{"active_profile":`, "", false},
		{"an empty file", ``, "", false},
		// Several values are several runs of the picker's program, measured against it side by side.
		{"a second value that names nothing", `{"active_profile":"a1"} {}`, "a1", true},
		{"a first value that names nothing", `null {"active_profile":"b2"}`, "b2", true},
		{"two names are one name no seat has", `{"active_profile":"a1"} {"active_profile":"b2"}`, "a1\nb2", true},
		{"a second value that is not an object", `{"active_profile":"a1"} [1]`, "", false},
		{"text that is not JSON after a name", `{"active_profile":"a1"} {`, "", false},
	}
	for _, row := range rows {
		home := reference.NewHome(t)
		home.WriteFile(t, filepath.Join(".clauth", statusFile), row.status)
		got, has := Store{Root: home.ClauthRoot()}.ActiveProfile()
		if got != row.want || has != row.wantHas {
			t.Errorf("%s: active profile = %q, %t; want %q, %t", row.name, got, has, row.want, row.wantHas)
		}
	}

	home := reference.NewHome(t)
	if got, has := (Store{Root: home.ClauthRoot()}).ActiveProfile(); has {
		t.Errorf("active profile = %q with no status file, want none", got)
	}
}

// The last resort applies a stricter credential test than a pool member gets: the file must be
// there, and a link must lead to one.
func TestHasCredentialFileFollowsALinkToItsTarget(t *testing.T) {
	home := reference.NewHome(t)
	store := Store{Root: home.ClauthRoot()}
	home.AddProfile(t, "a1", reference.NoUsageCache)
	home.AddProfileWithoutCredential(t, "dangling", reference.NoUsageCache)
	home.AddProfileWithoutCredential(t, "linked", reference.NoUsageCache)
	home.AddProfileWithoutCredential(t, "ghost", reference.NoUsageCache)
	if err := os.Symlink(filepath.Join(home.Dir, "no-such-target"), filepath.Join(home.ProfileDir("dangling"), credentialFile)); err != nil {
		t.Fatalf("creating a dangling credential link: %v", err)
	}
	realCredential := filepath.Join(home.ProfileDir("a1"), credentialFile)
	if err := os.Symlink(realCredential, filepath.Join(home.ProfileDir("linked"), credentialFile)); err != nil {
		t.Fatalf("creating a credential link: %v", err)
	}

	rows := []struct {
		profile string
		want    bool
	}{
		{"a1", true},
		{"linked", true},
		{"dangling", false},
		{"ghost", false},
		{"never-made", false},
	}
	for _, row := range rows {
		if got := store.HasCredentialFile(row.profile); got != row.want {
			t.Errorf("HasCredentialFile(%q) = %t, want %t", row.profile, got, row.want)
		}
	}
}

// A directory under profiles/ is a profile only when it holds a credential, and the names come back
// in bytewise order.
func TestRegisteredProfilesListsTheSeatsWithACredentialInNameOrder(t *testing.T) {
	home := reference.NewHome(t)
	for _, profile := range []string{"work-1", "home-0", "work-0"} {
		home.AddProfile(t, profile, reference.NoUsageCache)
	}
	home.AddProfileWithoutCredential(t, "ghost", reference.NoUsageCache)
	home.AddProfile(t, ".hidden", reference.NoUsageCache)
	home.WriteFile(t, filepath.Join(".clauth", profilesDirectory, "a-plain-file"), "")

	got := Store{Root: home.ClauthRoot()}.RegisteredProfiles()
	want := []string{"home-0", "work-0", "work-1"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("registered profiles = %v, want %v", got, want)
	}

	empty := reference.NewHome(t)
	if got := (Store{Root: empty.ClauthRoot()}).RegisteredProfiles(); len(got) != 0 {
		t.Errorf("registered profiles = %v with no profiles directory, want none", got)
	}
}
