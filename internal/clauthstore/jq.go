package clauthstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

// errWholeReadingLost marks an input the picker's jq program fails on. jq prints nothing for it, so
// the picker has no reading at all for that profile.
var errWholeReadingLost = errors.New("the usage cache cannot be read as a whole")

// jqObject is a decoded JSON object.
type jqObject = map[string]any

// utf8ByteOrderMark is the three bytes some writers put at the start of a UTF-8 file. jq skips it.
var utf8ByteOrderMark = []byte{0xEF, 0xBB, 0xBF}

// decodeSingleJSONValue decodes raw as exactly one JSON value. Numbers stay as written
// (json.Number), so a number too large for a float does not fail the decode.
func decodeSingleJSONValue(raw []byte) (any, error) {
	raw = bytes.TrimPrefix(raw, utf8ByteOrderMark)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, errWholeReadingLost
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errWholeReadingLost
	}
	return value, nil
}

// decodeEveryJSONValue decodes a file that may hold several JSON values one after another, as jq
// reads its input. Text that is not JSON anywhere in the file loses every value: jq has printed its
// answers for the values before it by then, and the picker discards them on jq's failure.
func decodeEveryJSONValue(raw []byte) ([]any, error) {
	raw = bytes.TrimPrefix(raw, utf8ByteOrderMark)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var values []any
	for {
		var value any
		err := decoder.Decode(&value)
		if errors.Is(err, io.EOF) {
			return values, nil
		}
		if err != nil {
			return nil, errWholeReadingLost
		}
		values = append(values, value)
	}
}

// jqField is jq's `.key`: the member of an object, null for a null input, and an error for anything
// else.
func jqField(value any, key string) (any, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case jqObject:
		return typed[key], nil
	default:
		return nil, errWholeReadingLost
	}
}

// jqOrNull is jq's `// null`: false and null both give way to null.
func jqOrNull(value any) any {
	if jqIsFalse(value) {
		return nil
	}
	return value
}

// jqNumber returns value as a float when it is a JSON number. A number past a float's range is
// clamped to the largest float, as jq clamps it.
func jqNumber(value any) (float64, bool) {
	number, isNumber := value.(json.Number)
	if !isNumber {
		return 0, false
	}
	parsed, err := strconv.ParseFloat(number.String(), 64)
	if err != nil {
		var rangeError *strconv.NumError
		if !errors.As(err, &rangeError) || !errors.Is(rangeError.Err, strconv.ErrRange) {
			return 0, false
		}
		if math.IsInf(parsed, 1) {
			return math.MaxFloat64, true
		}
		if math.IsInf(parsed, -1) {
			return -math.MaxFloat64, true
		}
	}
	return parsed, true
}

// jqIsTrue and jqIsFalse are jq's `== true` and `== false`.
func jqIsTrue(value any) bool {
	boolean, isBool := value.(bool)
	return isBool && boolean
}

func jqIsFalse(value any) bool {
	boolean, isBool := value.(bool)
	return isBool && !boolean
}

// Bounds of jq's fixed-point number format. jq prints a number in exponent form when its decimal
// point lies four or more places left of its first digit, or more than fifteen places right of its
// last one.
const (
	jqSmallestFixedDecimalPoint = -3
	jqFixedDigitsPastLast       = 15
)

// jqNumberText prints a number the way jq prints one: the shortest digits that read back as the
// same float, in fixed-point form unless the number is very small or very large.
func jqNumberText(value float64) string {
	// jq holds a number past the largest double at the largest double.
	if math.IsInf(value, 0) {
		value = math.Copysign(math.MaxFloat64, value)
	}
	if value == 0 {
		if math.Signbit(value) {
			return "-0"
		}
		return "0"
	}
	// The shortest digits and the exponent, read off Go's exponent form: d.ddde±xx.
	exponentForm := strconv.FormatFloat(value, 'e', -1, 64)
	mantissa, exponentText, _ := strings.Cut(exponentForm, "e")
	exponent, err := strconv.Atoi(exponentText)
	if err != nil {
		return exponentForm
	}
	digitCount := len(strings.NewReplacer("-", "", ".", "").Replace(mantissa))
	decimalPoint := exponent + 1
	if decimalPoint < jqSmallestFixedDecimalPoint || decimalPoint > digitCount+jqFixedDigitsPastLast {
		return exponentForm
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// tsvEscaper escapes a string the way jq's @tsv does.
var tsvEscaper = strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)

// jqTSVText is what the picker sees for a string that went through jq's @tsv.
func jqTSVText(text string) string { return tsvEscaper.Replace(text) }

// jqIsScalar reports whether @tsv can print a value. An array or an object in a row is an error.
func jqIsScalar(value any) bool {
	switch value.(type) {
	case jqObject, []any:
		return false
	default:
		return true
	}
}

// jqFirstKey is jq's `keys | .[0]`: the object's smallest key, or false for an empty object.
func jqFirstKey(object jqObject) (string, bool) {
	if len(object) == 0 {
		return "", false
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys[0], true
}

// jqToString is jq's `tostring` for a value that is neither null nor an object: a string is itself,
// and anything else is its JSON text.
func jqToString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case bool:
		return strconv.FormatBool(typed)
	default:
		var buffer bytes.Buffer
		encoder := json.NewEncoder(&buffer)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(typed); err != nil {
			return ""
		}
		return strings.TrimSuffix(buffer.String(), "\n")
	}
}
