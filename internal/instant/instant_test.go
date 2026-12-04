package instant

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// Epoch seconds of the two instants the picker's own table uses.
const (
	startOf2099UTC         = 4070908800
	startOf2099AtMinus0300 = 4070919600
	// A zone written `+0530` keeps all four digits as its hours: 530 hours and 30 minutes.
	startOf2099AtCompact0530 = startOf2099UTC - (530*60*60 + 30*60)
	startOfFebruary2099UTC   = 4073587200
	// 2099 is not a leap year, so 31 February is 3 March: 61 days into the year.
	thirdOfMarch2099UTC = startOf2099UTC + 61*24*60*60
)

// The picker's "RFC 3339: the zone is part of the instant" rows. Each pins a value, because a parser
// that ignores the zone still parses, and a wrong number satisfies a row that only asks for a number.
func TestParseReadsTheZoneAsPartOfTheInstant(t *testing.T) {
	rows := []struct {
		name string
		text string
		want int64
	}{
		{"a +00:00 offset is read as UTC", "2099-01-01T00:00:00.000000+00:00", startOf2099UTC},
		{"a Z designator is read as UTC", "2099-01-01T00:00:00Z", startOf2099UTC},
		{"a +hhmm offset is read as UTC", "2099-01-01T00:00:00+0000", startOf2099UTC},
		{"a +hhmm offset that is not zero keeps all four digits as its hours", "2099-01-01T00:00:00+0530", startOf2099AtCompact0530},
		{"a non-zero offset is applied", "2099-01-01T00:00:00-03:00", startOf2099AtMinus0300},
		{"no zone at all is read as UTC, not as local time", "2099-01-01T00:00:00", startOf2099UTC},
		{"the weekly instant of the same fixture", "2099-02-01T00:00:00.000000+00:00", startOfFebruary2099UTC},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			got, ok := Parse(row.text)
			if !ok {
				t.Fatalf("Parse(%q) did not parse", row.text)
			}
			if got != row.want {
				t.Errorf("Parse(%q) = %d, want %d", row.text, got, row.want)
			}
		})
	}
}

// An unparseable instant must never leave a number behind: a missing reset read as 0 puts a fresh
// window at maximum "about to reset" urgency, the opposite of the truth.
func TestParseRefusesWhatIsNotAnInstant(t *testing.T) {
	for _, text := range []string{
		"", "not a timestamp", "2099-01-01", "2099-13-01T00:00:00Z", "2099-01-32T00:00:00Z", "T00:00:00Z",
	} {
		if got, ok := Parse(text); ok {
			t.Errorf("Parse(%q) = %d, want it refused", text, got)
		}
	}
}

// strptime is lax and the picker inherits that. These are the laxities that reach a caller: each of
// them parses today, so each must parse here.
func TestParseKeepsWhatStrptimeLetsThrough(t *testing.T) {
	rows := []struct {
		name string
		text string
		want int64
	}{
		{"anything after the seconds is ignored", "2099-01-01T00:00:00 and more", startOf2099UTC},
		{"single-digit fields", "2099-1-1T0:0:0Z", startOf2099UTC},
		{"a space before a number", " 2099-01-01T00:00:00Z", startOf2099UTC},
		{"a day past the month's end carries into the next month", "2099-02-31T00:00:00Z", thirdOfMarch2099UTC},
		{"second 60 carries into the next minute", "2098-12-31T23:59:60Z", startOf2099UTC},
		{"a lowercase z", "2099-01-01T00:00:00z", startOf2099UTC},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			got, ok := Parse(row.text)
			if !ok || got != row.want {
				t.Errorf("Parse(%q) = %d, %v; want %d", row.text, got, ok, row.want)
			}
		})
	}
}

// unknownAnswer is what the picker publishes for an instant it could not read.
const unknownAnswer = "unknown"

// abortedAnswer marks a candidate on which the picker's parser stopped with a shell error.
const abortedAnswer = "aborted"

// The same strings through today's parser and through this one. A ported row can be ported wrongly;
// this cannot agree by accident.
func TestParseAgreesWithTheReferencePicker(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	home := reference.NewHome(t)
	candidates := instantCandidates()
	home.WriteFile(t, "instants.txt", strings.Join(candidates, "\n")+"\n")

	// Each candidate runs in its own subshell: a shell error inside the parser would otherwise end
	// the loop, and every later line would be read against the wrong candidate.
	answer := home.RunFunctions(t, dotfiles, `
while IFS= read -r candidate; do
  parsed="$( _claude_ts_delta "$candidate" >/dev/null 2>&1; print -r -- "$_CLAUDE_TS_ABS" )"
  print -r -- "${parsed:-`+abortedAnswer+`}"
done < "$HOME/instants.txt"`)
	lines := answer.Lines()
	if len(lines) != len(candidates) {
		t.Fatalf("the reference picker answered %d of %d candidates", len(lines), len(candidates))
	}
	for i, candidate := range candidates {
		want := lines[i]
		got := unknownAnswer
		if epoch, ok := Parse(candidate); ok {
			got = strconv.FormatInt(epoch, 10)
		}
		if want == abortedAnswer {
			// The parser's zone arithmetic failed in the shell. No instant was produced, and none
			// may be produced here.
			want = unknownAnswer
		}
		if got != want {
			t.Errorf("Parse(%q) = %s, the reference picker says %s", candidate, got, want)
		}
	}
}

// instantCandidates builds the strings the side-by-side run compares: every body crossed with every
// fraction and every zone spelling, plus strings that are not instants at all.
func instantCandidates() []string {
	bodies := []string{
		"2099-01-01T00:00:00",
		"2026-12-06T01:59:59",
		"2000-02-29T23:59:59",
		"2099-02-31T12:00:00",
		"2099-1-1T0:0:0",
		"1969-12-31T23:59:59",
		"0001-01-01T00:00:00",
		"9999-12-31T23:59:61",
		" 2099-01-01T00:00:00",
		"2099-01-01t00:00:00",
		"2099-01-01 00:00:00",
		"2099-01-01T24:00:00",
		"2099-00-01T00:00:00",
		"2099-01-01T00:60:00",
		"99-01-01T00:00:00",
		"20990-01-01T00:00:00",
	}
	fractions := []string{"", ".0", ".911518", ".", ".x"}
	zones := []string{
		"", "Z", "z", "+00:00", "-00:00", "+02:00", "-03:00", "+05:30", "-09:45", "+14:00",
		"+0000", "-0300", "+0530", "+1:30", "+01:3", "+123:4", "+001", "+00000", "+12:345",
		"+1:23456", "+11:2345", "+ab:cd", "+00:00Z", "ZZ", " +00:00", "+00:00 ",
		// Zones with no colon and too few digits: the picker still cuts five characters, so the
		// hour field takes in the end of the time.
		"+1", "-7", "+12", "-12", "+123", "-12345", "+123456", "+1:", ":30", "+-1:00", "++0100",
		"+00:0a", "a+12", "+0x10", "+08:09", "-0809",
	}
	candidates := make([]string, 0, len(bodies)*len(fractions)*len(zones)+8)
	for _, body := range bodies {
		for _, fraction := range fractions {
			for _, zone := range zones {
				candidates = append(candidates, body+fraction+zone)
			}
		}
	}
	candidates = append(candidates,
		"not a timestamp", "2099-01-01", "+00:00", "Z", "12345", "true", "T", "-",
	)
	for hour := 0; hour <= 23; hour += 7 {
		candidates = append(candidates, fmt.Sprintf("2031-07-04T%02d:15:30.5+%02d:00", hour, hour%13))
	}
	return candidates
}
