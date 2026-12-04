// Package report prints a pick's answer: the JSON object, the bare seat name, the `--explain`
// block and the refusal line.
//
// It decides nothing. Every figure it prints comes from the outcome it is handed, and the one
// string it ever prints out of a usage cache is the plan's tier.
package report

import (
	"fmt"
	"strings"
)

// object is a JSON object whose members keep the order they were written in.
type object []member

// member is one key of an object and its value.
type member struct {
	key   string
	value any
}

// array is a JSON array.
type array []any

// number is a JSON number as the text it is printed as.
type number string

// indentStep is how far each level of the JSON answer is indented, as jq indents it.
const indentStep = "  "

// replacementCharacter is what a byte that is not UTF-8 is printed as.
const replacementCharacter = "�"

// renderJSON prints a value as jq prints one: two spaces a level, a key and its value on one line,
// and an empty object or array closed on the line it opens.
//
// The value is built from object, array, number, string, bool and nil. Anything else is a fault in
// this package and is printed as null.
func renderJSON(value any) string {
	var text strings.Builder
	writeJSON(&text, value, "")
	return text.String()
}

// writeJSON writes one value at the given indent.
func writeJSON(text *strings.Builder, value any, indent string) {
	switch typed := value.(type) {
	case object:
		if len(typed) == 0 {
			text.WriteString("{}")
			return
		}
		inner := indent + indentStep
		text.WriteString("{\n")
		for index, entry := range typed {
			if index > 0 {
				text.WriteString(",\n")
			}
			text.WriteString(inner)
			writeJSONString(text, entry.key)
			text.WriteString(": ")
			writeJSON(text, entry.value, inner)
		}
		text.WriteString("\n" + indent + "}")
	case array:
		if len(typed) == 0 {
			text.WriteString("[]")
			return
		}
		inner := indent + indentStep
		text.WriteString("[\n")
		for index, entry := range typed {
			if index > 0 {
				text.WriteString(",\n")
			}
			text.WriteString(inner)
			writeJSON(text, entry, inner)
		}
		text.WriteString("\n" + indent + "]")
	case number:
		text.WriteString(string(typed))
	case string:
		writeJSONString(text, typed)
	case bool:
		if typed {
			text.WriteString("true")
		} else {
			text.WriteString("false")
		}
	default:
		text.WriteString("null")
	}
}

// renderCompactJSON prints a value on one line, with nothing between its parts: the form of a
// journal line. A string's own line breaks are escaped, so the text holds none.
func renderCompactJSON(value any) string {
	var text strings.Builder
	writeCompactJSON(&text, value)
	return text.String()
}

// writeCompactJSON writes one value with no white space around it.
func writeCompactJSON(text *strings.Builder, value any) {
	switch typed := value.(type) {
	case object:
		text.WriteByte('{')
		for index, entry := range typed {
			if index > 0 {
				text.WriteByte(',')
			}
			writeJSONString(text, entry.key)
			text.WriteByte(':')
			writeCompactJSON(text, entry.value)
		}
		text.WriteByte('}')
	case array:
		text.WriteByte('[')
		for index, entry := range typed {
			if index > 0 {
				text.WriteByte(',')
			}
			writeCompactJSON(text, entry)
		}
		text.WriteByte(']')
	default:
		// A value with no parts is written the same in both forms.
		writeJSON(text, value, "")
	}
}

// Characters jq writes as an escape of their own.
var shortEscapes = map[rune]string{
	'"':  `\"`,
	'\\': `\\`,
	'\b': `\b`,
	'\f': `\f`,
	'\n': `\n`,
	'\r': `\r`,
	'\t': `\t`,
}

// Bounds of the characters jq writes as a `\u` escape: the control characters and DEL.
const (
	firstPrintableCharacter = 0x20
	deleteCharacter         = 0x7f
)

// Bounds of UTF-8, as jq's decoder holds them.
const (
	// A continuation byte is marked by its two high bits, and carries the other six.
	continuationMarkMask    = 0xc0
	continuationMark        = 0x80
	continuationPayloadBits = 6
	continuationPayloadMask = 0x3f
	firstSurrogate          = 0xd800
	lastSurrogate           = 0xdfff
	lastCodepoint           = 0x10ffff
)

// By a sequence's length in bytes: the bits of its first byte that carry the character, and the
// lowest character that may be written that long. A lower one is an overlong form.
var (
	leadPayloadMask = [...]byte{0, 0x7f, 0x1f, 0x0f, 0x07}
	lowestCodepoint = [...]rune{0, 0, 0x80, 0x800, 0x10000}
)

// Bounds of a sequence's first byte, by the sequence's length in bytes. 0xc0 and 0xc1 could only
// start an overlong form, and a byte past 0xf4 a character past the last one.
const (
	// A byte below this one is a character on its own.
	firstByteOfLongerSequences = 0x80
	firstTwoByteLead           = 0xc2
	lastTwoByteLead            = 0xdf
	firstThreeByteLead         = 0xe0
	lastThreeByteLead          = 0xef
	firstFourByteLead          = 0xf0
	lastFourByteLead           = 0xf4
)

// codingLength is how many bytes a sequence that starts with the given byte has, and 0 for a byte
// that starts none: a continuation byte, and the bytes UTF-8 never uses.
func codingLength(first byte) int {
	switch {
	case first < firstByteOfLongerSequences:
		return 1
	case first >= firstTwoByteLead && first <= lastTwoByteLead:
		return 2
	case first >= firstThreeByteLead && first <= lastThreeByteLead:
		return 3
	case first >= firstFourByteLead && first <= lastFourByteLead:
		return 4
	default:
		return 0
	}
}

// nextCharacter reads the character text starts with, as jq's decoder does, and says how many
// bytes it took. An unreadable run is taken whole, so that it is replaced once: a sequence cut
// short by the end of the text or by a byte that starts a new character, an overlong form, a
// surrogate, and a character past the last one.
func nextCharacter(text string) (character rune, size int, isReadable bool) {
	length := codingLength(text[0])
	switch {
	case length == 0:
		return 0, 1, false
	case length > len(text):
		return 0, len(text), false
	}
	character = rune(text[0] & leadPayloadMask[length])
	for index := 1; index < length; index++ {
		if text[index]&continuationMarkMask != continuationMark {
			return 0, index, false
		}
		character = character<<continuationPayloadBits | rune(text[index]&continuationPayloadMask)
	}
	isSurrogate := character >= firstSurrogate && character <= lastSurrogate
	if character < lowestCodepoint[length] || isSurrogate || character > lastCodepoint {
		return 0, length, false
	}
	return character, length, true
}

// writeJSONString writes text as a JSON string, escaping what jq escapes and nothing else: the
// quote, the backslash, the control characters and DEL. Bytes that are not UTF-8 become the
// replacement character, one for each run of them jq reads as one.
func writeJSONString(text *strings.Builder, value string) {
	text.WriteByte('"')
	for len(value) > 0 {
		character, size, isReadable := nextCharacter(value)
		value = value[size:]
		switch {
		case !isReadable:
			text.WriteString(replacementCharacter)
		case shortEscapes[character] != "":
			text.WriteString(shortEscapes[character])
		case character < firstPrintableCharacter || character == deleteCharacter:
			fmt.Fprintf(text, `\u%04x`, character)
		default:
			text.WriteRune(character)
		}
	}
	text.WriteByte('"')
}

// wholeNumber is a figure held as text, as the JSON answer reports it: the number, without the
// padding zeros it may have been written with, and null for anything that is not a whole number.
//
// An unknown must not become 0. The readers exist to keep "absent" and "measured zero" apart, and
// this is the last place the two could be collapsed, in the output a machine consumes.
func wholeNumber(text string) any {
	digits := strings.TrimPrefix(text, "-")
	if digits == "" {
		return nil
	}
	for index := 0; index < len(digits); index++ {
		if digits[index] < '0' || digits[index] > '9' {
			return nil
		}
	}
	sign := text[:len(text)-len(digits)]
	digits = strings.TrimLeft(digits, "0")
	if digits == "" {
		digits = "0"
	}
	return number(sign + digits)
}

// textOrNull is a text as the JSON answer reports it: null when there is none.
func textOrNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}
