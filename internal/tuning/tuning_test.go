package tuning

import "testing"

// environment is a Lookup over a fixed set of variables.
func environment(variables map[string]string) Lookup {
	return func(name string) (string, bool) {
		value, isSet := variables[name]
		return value, isSet
	}
}

func TestRankerFromUsesThePickersDefaults(t *testing.T) {
	ranker := RankerFrom(environment(nil))
	want := Ranker{
		FiveHourExhaustedPercent: 97,
		// 101 is out of reach on purpose: the weekly window demotes and does not refuse.
		WeekExhaustedPercent: 101,
		// 3600 and not the first design's 900: nothing refreshes a cache more often than that.
		CacheMaxAgeSeconds: 3600,
		WeekSpentPercent:   100,
	}
	if ranker != want {
		t.Errorf("defaults = %+v, want %+v", ranker, want)
	}
}

// The week-spent knob is validated before any arithmetic. Read as the shell reads a bare word, an
// unusable value is 0, every measured week is then "at or past" it, and one typo refuses every
// headless launch on the machine.
func TestRankerFromValidatesTheWeekSpentKnob(t *testing.T) {
	rows := []struct {
		name        string
		value       string
		wantPercent int64
		wantIgnored string
	}{
		{"a usable value is honoured", "10", 10, ""},
		{"an unusable word falls back to 100, not to 0", "oops", 100, "oops"},
		{"a negative one falls back as well", "-1", 100, "-1"},
		{"a fraction falls back", "99.5", 100, "99.5"},
		{"an empty value is the default and raises nothing", "", 100, ""},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			ranker := RankerFrom(environment(map[string]string{WeekSpentVariable: row.value}))
			if ranker.WeekSpentPercent != row.wantPercent {
				t.Errorf("WeekSpentPercent = %d, want %d", ranker.WeekSpentPercent, row.wantPercent)
			}
			if ranker.IgnoredWeekSpent != row.wantIgnored {
				t.Errorf("IgnoredWeekSpent = %q, want %q", ranker.IgnoredWeekSpent, row.wantIgnored)
			}
		})
	}
}

// The other three knobs are used unvalidated today, so they read as the shell's arithmetic reads
// them. A bare word is the name of an unset variable, which is 0: a known trap, kept for parity.
func TestRankerFromReadsTheUnvalidatedKnobsAsTheShellDoes(t *testing.T) {
	rows := []struct {
		name  string
		value string
		want  int64
	}{
		{"a whole number is itself", "60", 60},
		{"a bare word is 0", "oops", 0},
		{"blanks only are 0 too", " \t ", 0},
		{"a negative number is itself", "-5", -5},
		{"a signed number is itself", "+5", 5},
		{"surrounding blanks are ignored", " 60 ", 60},
		{"an empty value is the default", "", DefaultRankerCacheMaxAgeSeconds},
		{"a fraction falls back to the default", "1.5", DefaultRankerCacheMaxAgeSeconds},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			ranker := RankerFrom(environment(map[string]string{CacheMaxAgeVariable: row.value}))
			if ranker.CacheMaxAgeSeconds != row.want {
				t.Errorf("CacheMaxAgeSeconds = %d, want %d", ranker.CacheMaxAgeSeconds, row.want)
			}
		})
	}
}
