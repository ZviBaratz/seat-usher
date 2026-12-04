package tuning

import "testing"

// The gate's defaults are the picker's: a cap of 95 points, a reading no older than ten minutes
// (against the ranker's hour, read from the same variable), the worst measured rate, and a week
// spent at 100.
func TestGateFromUsesThePickersDefaults(t *testing.T) {
	gate := GateFrom(environment(nil), nil, "claude-fable-5-1", "high")
	want := Gate{
		MaxPercent:         Whole{Text: "95", IsWhole: true, Value: 95},
		CacheMaxAgeSeconds: Whole{Text: "600", IsWhole: true, Value: 600},
		Rate:               Whole{Text: "115", IsWhole: true, Value: 115},
		RateSource:         "CLAUDE_PICK_RATE_DEFAULT",
		WeekSpentPercent:   Whole{Text: "100", IsWhole: true, Value: 100},
	}
	if gate != want {
		t.Errorf("defaults = %+v, want %+v", gate, want)
	}
}

// The week-spent line has one default, written twice: as a number for the ranker and as text for
// the gate, which quotes it. The two must not drift apart.
func TestTheWeekSpentDefaultIsOneNumber(t *testing.T) {
	if whole := WholeFrom(DefaultWeekSpentPercentText); !whole.IsWhole || whole.Value != DefaultWeekSpentPercent {
		t.Errorf("the gate's default is %q and the ranker's %d, want one number", DefaultWeekSpentPercentText, DefaultWeekSpentPercent)
	}
}

// One variable, two defaults. Setting it sets both thresholds, and leaving it unset must not hand
// the gate the ranker's hour: a seat at 30% three hours ago can be at 100% now.
func TestGateAndRankerReadOneCacheAgeVariableWithTheirOwnDefaults(t *testing.T) {
	unset := environment(nil)
	if gate, ranker := GateFrom(unset, nil, "m", "e"), RankerFrom(unset); gate.CacheMaxAgeSeconds.Value != 600 || ranker.CacheMaxAgeSeconds != 3600 {
		t.Errorf("unset: the gate believes %ds and the ranker %ds, want 600 and 3600",
			gate.CacheMaxAgeSeconds.Value, ranker.CacheMaxAgeSeconds)
	}
	set := environment(map[string]string{CacheMaxAgeVariable: "20000"})
	if gate, ranker := GateFrom(set, nil, "m", "e"), RankerFrom(set); gate.CacheMaxAgeSeconds.Value != 20000 || ranker.CacheMaxAgeSeconds != 20000 {
		t.Errorf("set to 20000: the gate believes %ds and the ranker %ds, want 20000 for both",
			gate.CacheMaxAgeSeconds.Value, ranker.CacheMaxAgeSeconds)
	}
}

// A setting is kept as it was written beside its value, and nothing is taken for a number that is
// not plain digits. Measured on the zsh picker, 2026-12-04, for each row but the last.
func TestWholeFromReadsOnlyPlainDigits(t *testing.T) {
	rows := []struct {
		name      string
		text      string
		wantWhole bool
		wantValue int64
	}{
		{"plain digits are a whole number", "95", true, 95},
		{"zero is a whole number, and whether it is allowed is the gate's rule", "0", true, 0},
		{"padding zeros are ignored, as the shell's arithmetic ignores them", "095", true, 95},
		{"a word is not a number", "abc", false, 0},
		{"a number with a letter after it is not one", "1x", false, 0},
		{"a negative number is not plain digits", "-100", false, 0},
		{"a sign is not a digit", "+95", false, 0},
		{"a blank before the digits is not a digit", " 95", false, 0},
		{"a fraction is not a whole number", "9.5", false, 0},
		{"nothing at all is not a number", "", false, 0},
		// The shell truncates such a number and computes with what is left. Here it is unusable.
		{"more digits than a number holds is not usable", "10000000000000000000", false, 0},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			whole := WholeFrom(row.text)
			if whole.Text != row.text {
				t.Errorf("Text = %q, want the setting as written, %q", whole.Text, row.text)
			}
			if whole.IsWhole != row.wantWhole || whole.Value != row.wantValue {
				t.Errorf("WholeFrom(%q) = whole %t, value %d; want whole %t, value %d",
					row.text, whole.IsWhole, whole.Value, row.wantWhole, row.wantValue)
			}
		})
	}
}

// An unset or empty variable is its default, as `${VAR:-default}` reads it.
func TestGateFromReadsAnEmptyVariableAsItsDefault(t *testing.T) {
	gate := GateFrom(environment(map[string]string{
		GateMaxVariable:     "",
		CacheMaxAgeVariable: "",
		RateDefaultVariable: "",
		WeekSpentVariable:   "",
	}), nil, "m", "e")
	if gate.MaxPercent.Text != "95" || gate.CacheMaxAgeSeconds.Text != "600" || gate.Rate.Text != "115" || gate.WeekSpentPercent.Text != "100" {
		t.Errorf("empty variables read as %+v, want every default", gate)
	}
}

// The rate table is keyed "<model>:<effort>", exactly as written. Measured on the zsh picker,
// 2026-12-04: the key is the two texts joined by a colon and nothing more, so case counts, a model
// alias with brackets is a key like any other, and the environment is never a rate source.
func TestGateFromTakesTheRateFromTheTableWhenThePairIsListed(t *testing.T) {
	rates := map[string]string{
		"claude-sonnet-5:medium": "20",
		"opus[1m]:high":          "30",
		"Fable:high":             "40",
		"a:b:c":                  "50",
		"listed-empty:high":      "",
		"listed-word:high":       "fast",
	}
	rows := []struct {
		name          string
		model, effort string
		wantText      string
		wantSource    string
	}{
		{"a listed pair uses its own rate", "claude-sonnet-5", "medium", "20", "CLAUDE_PICK_RATES[claude-sonnet-5:medium]"},
		{"an unlisted pair uses the default", "claude-sonnet-5", "high", "115", "CLAUDE_PICK_RATE_DEFAULT"},
		{"a model alias with brackets is a key like any other", "opus[1m]", "high", "30", "CLAUDE_PICK_RATES[opus[1m]:high]"},
		{"the key is matched with its case", "Fable", "high", "40", "CLAUDE_PICK_RATES[Fable:high]"},
		{"another case is another key", "fable", "high", "115", "CLAUDE_PICK_RATE_DEFAULT"},
		{"the key is the two texts joined by a colon: a colon in the model", "a:b", "c", "50", "CLAUDE_PICK_RATES[a:b:c]"},
		{"the key is the two texts joined by a colon: a colon in the effort", "a", "b:c", "50", "CLAUDE_PICK_RATES[a:b:c]"},
		{"a listed entry that is empty is used, not passed over for the default", "listed-empty", "high", "", "CLAUDE_PICK_RATES[listed-empty:high]"},
		{"a listed entry that is a word is used, for the gate to refuse and name", "listed-word", "high", "fast", "CLAUDE_PICK_RATES[listed-word:high]"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			gate := GateFrom(environment(nil), rates, row.model, row.effort)
			if gate.Rate.Text != row.wantText || gate.RateSource != row.wantSource {
				t.Errorf("rate = %q from %s, want %q from %s", gate.Rate.Text, gate.RateSource, row.wantText, row.wantSource)
			}
		})
	}
}

// The table's row "gate: an unlisted model/effort uses the default rate 115": a variable that looks
// like a rate table is not one. Only the pool table carries rates.
func TestGateFromIgnoresRatesInTheEnvironment(t *testing.T) {
	gate := GateFrom(environment(map[string]string{
		"CLAUDE_PICK_RATES_OVERRIDE": "claude-sonnet-5:medium=20",
		RateTableName:                "claude-sonnet-5:medium=20",
	}), nil, "claude-sonnet-5", "medium")
	if gate.Rate.Text != "115" || gate.RateSource != RateDefaultVariable {
		t.Errorf("rate = %q from %s, want the default 115 from %s", gate.Rate.Text, gate.RateSource, RateDefaultVariable)
	}
}
