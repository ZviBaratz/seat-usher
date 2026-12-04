package reference

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// JSONNull is how a JSON answer writes a field that holds nothing.
const JSONNull = "null"

// DecodeAnswer reads the picker's JSON answer into its fields. A number is kept as the text it was
// printed as, so that a comparison sees what was printed and not what a float made of it.
func DecodeAnswer(stdout string) (map[string]any, error) {
	decoder := json.NewDecoder(strings.NewReader(stdout))
	decoder.UseNumber()
	var answer map[string]any
	if err := decoder.Decode(&answer); err != nil {
		return nil, fmt.Errorf("decoding the picker's answer: %w", err)
	}
	return answer, nil
}

// JSONText is a decoded value as compact JSON, with an object's keys in order. Values are compared
// as JSON text, so that a null, a number and a string can never read as one another.
func JSONText(value any) string {
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return fmt.Sprintf("unprintable (%v)", err)
	}
	return strings.TrimSuffix(text.String(), "\n")
}

// wholeNumberPattern is a whole number as the picker's JSON accepts one: digits, with or without a
// minus sign.
var wholeNumberPattern = regexp.MustCompile(`^-?[0-9]+$`)

// WholeNumberJSON is a figure the picker holds as text, as its JSON reports it: the number, without
// the padding zeros it may have been written with, and null for anything that is not a whole number.
func WholeNumberJSON(text string) string {
	if !wholeNumberPattern.MatchString(text) {
		return JSONNull
	}
	sign := ""
	if strings.HasPrefix(text, "-") {
		sign, text = "-", text[1:]
	}
	digits := strings.TrimLeft(text, "0")
	if digits == "" {
		return "0"
	}
	return sign + digits
}
