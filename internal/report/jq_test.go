package report

import (
	"os/exec"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// oddStrings are strings that need escaping, or that jq writes in a way of its own.
var oddStrings = []string{
	"", "plain", `a "quoted" word`, `back\slash`, "tab\there", "line\nbreak", "carriage\rreturn",
	"bell\x07", "backspace\b", "form\ffeed", "escape\x1b[0m", "unit\x1fseparator", "delete\x7f",
	"<script>&amp;</script>", "em — dash", "line\u2028separator", "emoji 🙂", "not\xffutf8", "cut\xe2\x82",
	"'single'", "$HOME `id`", "/slash/",
	// Bytes that are not UTF-8, in each way a sequence can go wrong.
	"lone\x80continuation", "two\x80\x80continuations", "short\xc3", "short\xf0\x9f\x99",
	"cut\xc3by ascii", "cut\xe2\x82by ascii", "cut\xe2by ascii", "cut\xf0\x9fby ascii", "cut\xe2\xc3\xa9by a lead",
	"overlong\xc0\x80", "overlong\xe0\x80\x80", "overlong\xf0\x80\x80\x80", "surrogate\xed\xa0\x80",
	"past the end\xf4\x90\x80\x80", "never used\xf5\x80\x80\x80", "never used\xff\xfe", "odd\xe2\xc0\x80continuation",
	"\xc3", "\x80", "valid \xc3\xa9 beside \xff invalid",
}

func TestStringsAreEscapedAsJQEscapesThem(t *testing.T) {
	rows := map[string]string{
		"":                          `""`,
		`a "quoted" word`:           `"a \"quoted\" word"`,
		`back\slash`:                `"back\\slash"`,
		"tab\tline\nfeed\rback\b\f": `"tab\tline\nfeed\rback\b\f"`,
		"bell\x07":                  `"bell\u0007"`,
		"delete\x7f":                `"delete\u007f"`,
		"<a>&\u2028":                "\"<a>&\u2028\"",
		"not\xffutf8":               "\"not\ufffdutf8\"",
		"cut\xe2\x82":               "\"cut\ufffd\"",
		"cut\xe2\x82!":              "\"cut\ufffd!\"",
		"two\x80\x80":               "\"two\ufffd\ufffd\"",
		"overlong\xe0\x80\x80":      "\"overlong\ufffd\"",
	}
	for text, want := range rows {
		if got := renderJSON(text); got != want {
			t.Errorf("%q: got %s, want %s", text, got, want)
		}
	}
}

// TestStringsAgreeWithJQ writes every odd string with jq itself and with this package, and fails
// where the two differ. It runs where the reference picker is at hand, since that is where a jq
// is known to be installed.
func TestStringsAgreeWithJQ(t *testing.T) {
	reference.Dotfiles(t)
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skipf("jq is not installed: %v", err)
	}
	for _, text := range oddStrings {
		printed, err := exec.Command(jq, "-n", "--arg", "value", text, `{key: $value, list: [$value], empty: {}, none: []}`).Output()
		if err != nil {
			t.Errorf("%q: jq failed: %v", text, err)
			continue
		}
		got := renderJSON(object{{"key", text}, {"list", array{text}}, {"empty", object{}}, {"none", array{}}}) + "\n"
		if got != string(printed) {
			t.Errorf("%q:\n--- this package\n%s--- jq\n%s", text, got, printed)
		}
	}
}

func TestAFigureIsANumberOrNullAndNeverZeroForUnknown(t *testing.T) {
	rows := []struct {
		text string
		want string
	}{
		{"0", "0"}, {"42", "42"}, {"095", "95"}, {"000", "0"}, {"-7", "-7"}, {"-007", "-7"},
		{"unknown", "null"}, {"", "null"}, {"-", "null"}, {"4.5", "null"}, {"1e3", "null"}, {"+5", "null"}, {" 5", "null"},
	}
	for _, row := range rows {
		if got := renderJSON(wholeNumber(row.text)); got != row.want {
			t.Errorf("%q: got %s, want %s", row.text, got, row.want)
		}
	}
}

func TestOneLineHoldsTheSameValueAsTheIndentedForm(t *testing.T) {
	value := object{
		{"text", "line\nbreak"}, {"number", number("7")}, {"flag", true}, {"nothing", nil},
		{"list", array{"a", number("1"), object{{"k", false}}}}, {"empty", object{}}, {"none", array{}},
	}
	want := `{"text":"line\nbreak","number":7,"flag":true,"nothing":null,"list":["a",1,{"k":false}],"empty":{},"none":[]}`
	if got := renderCompactJSON(value); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
