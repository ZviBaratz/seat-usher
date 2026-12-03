// Package instant reads the reset instants clauth writes, the way the zsh picker reads them.
//
// The zsh picker (`_claude_ts_delta`) splits an RFC 3339 string into a broken-down time and a zone,
// parses the first with strptime and applies the second arithmetically. This package accepts exactly
// what that pair accepts, including what glibc's strptime lets through: single-digit fields, spaces
// before a number, a day past the month's end, and anything at all after the seconds.
package instant

import (
	"strconv"
	"strings"
	"time"
)

// Lengths of the two zone spellings the picker cuts off the end of an instant.
const (
	colonZoneLength   = len("+00:00")
	compactZoneLength = len("+0000")
)

// Seconds in the two units a zone offset is written in.
const (
	secondsPerHour   = 3600
	secondsPerMinute = 60
)

// maxOffsetFieldLength bounds a zone field so that its value cannot overflow. A zone is cut to six
// characters at most, so no real field is longer.
const maxOffsetFieldLength = 5

// Parse returns the epoch second that text names.
//
// It reports false for an empty string and for one the picker's parser would not read. A string with
// no zone is read as UTC, as the picker reads it.
func Parse(text string) (epochSeconds int64, ok bool) {
	if text == "" {
		return 0, false
	}
	body, offsetSeconds, ok := splitZone(text)
	if !ok {
		return 0, false
	}
	// The picker cuts the fraction, and everything after it, at the first dot.
	if dot := strings.IndexByte(body, '.'); dot >= 0 {
		body = body[:dot]
	}
	wallClock, ok := scanBrokenDownTime(body)
	if !ok {
		return 0, false
	}
	// time.Date normalises a day past the month's end and a second past 59 the way mktime does.
	utc := time.Date(wallClock.year, time.Month(wallClock.month), wallClock.day,
		wallClock.hour, wallClock.minute, wallClock.second, 0, time.UTC)
	return utc.Unix() - offsetSeconds, true
}

// splitZone separates the zone from the rest of an instant and returns the zone as seconds east of UTC.
//
// The three spellings are tried in the picker's order: a trailing Z, then `±hh:mm`, then `±hhmm`. The
// picker always cuts a fixed number of characters for the last two, whatever the digits' count, so a
// zone with an unusual number of digits takes part of the time with it. That is reproduced here.
//
// It reports false where the picker's arithmetic on the cut zone fails. Those inputs are malformed,
// and no instant clauth writes reaches that path.
func splitZone(text string) (body string, offsetSeconds int64, ok bool) {
	last := text[len(text)-1]
	var zoneLength int
	switch {
	case last == 'Z' || last == 'z':
		return text[:len(text)-1], 0, true
	case endsWithColonOffset(text):
		zoneLength = colonZoneLength
	case endsWithCompactOffset(text):
		zoneLength = compactZoneLength
	default:
		return text, 0, true
	}
	if len(text) < zoneLength {
		return "", 0, false
	}
	zone := text[len(text)-zoneLength:]
	body = text[:len(text)-zoneLength]

	afterSign := zone[1:]
	hoursText := afterSign
	if colon := strings.IndexByte(afterSign, ':'); colon >= 0 {
		hoursText = afterSign[:colon]
	}
	minutesText := afterSign
	if colon := strings.LastIndexByte(afterSign, ':'); colon >= 0 {
		minutesText = afterSign[colon+1:]
	}
	if !isSignDigitsColonDigits(zone) {
		// The compact spelling, or a cut that landed mid-zone: the picker takes the last two
		// characters as the minutes and leaves the hours field as it is.
		minutesText = afterSign[len(afterSign)-2:]
	}
	offsetSeconds, ok = evaluateOffset(hoursText, minutesText)
	if !ok {
		return "", 0, false
	}
	if zone[0] == '-' {
		offsetSeconds = -offsetSeconds
	}
	return body, offsetSeconds, true
}

// endsWithColonOffset reports whether text ends with a sign, digits, a colon and digits.
func endsWithColonOffset(text string) bool {
	end := len(text)
	afterColon := trailingDigitsStart(text, end)
	if afterColon == end || afterColon == 0 || text[afterColon-1] != ':' {
		return false
	}
	colon := afterColon - 1
	afterSign := trailingDigitsStart(text, colon)
	if afterSign == colon || afterSign == 0 {
		return false
	}
	return isSign(text[afterSign-1])
}

// endsWithCompactOffset reports whether text ends with a digit, a sign and digits.
func endsWithCompactOffset(text string) bool {
	end := len(text)
	afterSign := trailingDigitsStart(text, end)
	if afterSign == end || afterSign < 2 {
		return false
	}
	return isSign(text[afterSign-1]) && isDigit(text[afterSign-2])
}

// trailingDigitsStart returns the index where the run of digits ending just before end begins. It
// returns end when the character before end is not a digit.
func trailingDigitsStart(text string, end int) int {
	start := end
	for start > 0 && isDigit(text[start-1]) {
		start--
	}
	return start
}

// isSignDigitsColonDigits reports whether zone is one character, digits, a colon and digits. The
// first character is any character at all: that is the picker's own test.
func isSignDigitsColonDigits(zone string) bool {
	afterFirst := zone[1:]
	colon := strings.IndexByte(afterFirst, ':')
	if colon <= 0 || colon == len(afterFirst)-1 {
		return false
	}
	return isAllDigits(afterFirst[:colon]) && isAllDigits(afterFirst[colon+1:])
}

// evaluateOffset computes a zone offset in seconds from the two fields the picker cut out of it.
//
// The picker pastes the fields into one arithmetic expression, `10#<hours> * 3600 + 10#<minutes> * 60`,
// and lets the shell evaluate it. For `+02:00` the fields are `02` and `00` and the result is plain.
// For a zone with an unusual number of digits the cut lands elsewhere, a field can carry a sign or
// come out empty, and the shell still evaluates what it was given: `10#` with no digits is 0, and
// the rest of the field continues the expression. That evaluation is reproduced for fields made of
// digits and signs, which is every malformed zone that still looks numeric.
//
// A field holding any other character is refused. The shell refuses most of those too.
func evaluateOffset(hoursText, minutesText string) (int64, bool) {
	if !isDigitsAndSigns(hoursText) || !isDigitsAndSigns(minutesText) {
		return 0, false
	}
	expression := "10#" + hoursText + " * " + strconv.Itoa(secondsPerHour) +
		" + 10#" + minutesText + " * " + strconv.Itoa(secondsPerMinute)
	return evaluateShellSum(expression)
}

// isDigitsAndSigns reports whether text holds nothing but digits, plus and minus. Empty text does.
func isDigitsAndSigns(text string) bool {
	if len(text) > maxOffsetFieldLength {
		return false
	}
	for i := 0; i < len(text); i++ {
		if !isDigit(text[i]) && !isSign(text[i]) {
			return false
		}
	}
	return true
}

// shellToken is one token of the small arithmetic language evaluateShellSum reads.
type shellToken struct {
	// operator is '+', '-' or '*', or 0 for a number.
	operator byte
	value    int64
}

// base10Prefix is the shell's spelling for "the digits that follow are base 10".
const base10Prefix = "10#"

// evaluateShellSum evaluates an expression of base-10 numbers, unary and binary plus and minus, and
// multiplication, with the shell's precedence. It reports false for anything the shell would reject,
// including the `++` and `--` operators, which need a variable to act on.
func evaluateShellSum(expression string) (int64, bool) {
	tokens, ok := tokenizeShellSum(expression)
	if !ok {
		return 0, false
	}
	parser := shellSumParser{tokens: tokens}
	value, ok := parser.sum()
	if !ok || parser.position != len(tokens) {
		return 0, false
	}
	return value, true
}

// tokenizeShellSum splits an expression into numbers and operators.
func tokenizeShellSum(expression string) ([]shellToken, bool) {
	var tokens []shellToken
	position := 0
	for position < len(expression) {
		current := expression[position]
		switch {
		case current == ' ':
			position++
		case strings.HasPrefix(expression[position:], base10Prefix):
			// A base prefix with no digits after it is zero.
			position += len(base10Prefix)
			digitsEnd := position
			for digitsEnd < len(expression) && isDigit(expression[digitsEnd]) {
				digitsEnd++
			}
			value, ok := parseDigits(expression[position:digitsEnd])
			if !ok {
				return nil, false
			}
			tokens = append(tokens, shellToken{value: value})
			position = digitsEnd
		case isDigit(current):
			digitsEnd := position
			for digitsEnd < len(expression) && isDigit(expression[digitsEnd]) {
				digitsEnd++
			}
			value, ok := parseDigits(expression[position:digitsEnd])
			if !ok {
				return nil, false
			}
			tokens = append(tokens, shellToken{value: value})
			position = digitsEnd
		case isSign(current):
			if position+1 < len(expression) && expression[position+1] == current {
				return nil, false
			}
			tokens = append(tokens, shellToken{operator: current})
			position++
		case current == '*':
			tokens = append(tokens, shellToken{operator: '*'})
			position++
		default:
			return nil, false
		}
	}
	return tokens, true
}

// parseDigits reads a run of digits as a base-10 number. An empty run is zero.
func parseDigits(digits string) (int64, bool) {
	if digits == "" {
		return 0, true
	}
	value, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

// shellSumParser evaluates a token list by recursive descent.
type shellSumParser struct {
	tokens   []shellToken
	position int
}

// peekOperator returns the operator at the current position, or 0 at a number or at the end.
func (p *shellSumParser) peekOperator() byte {
	if p.position >= len(p.tokens) {
		return 0
	}
	return p.tokens[p.position].operator
}

// sum reads products joined by plus and minus.
func (p *shellSumParser) sum() (int64, bool) {
	total, ok := p.product()
	if !ok {
		return 0, false
	}
	for {
		operator := p.peekOperator()
		if operator != '+' && operator != '-' {
			return total, true
		}
		p.position++
		right, ok := p.product()
		if !ok {
			return 0, false
		}
		if operator == '+' {
			total += right
		} else {
			total -= right
		}
	}
}

// product reads signed numbers joined by multiplication.
func (p *shellSumParser) product() (int64, bool) {
	total, ok := p.signedNumber()
	if !ok {
		return 0, false
	}
	for p.peekOperator() == '*' {
		p.position++
		right, ok := p.signedNumber()
		if !ok {
			return 0, false
		}
		total *= right
	}
	return total, true
}

// signedNumber reads a number with any run of unary signs before it.
func (p *shellSumParser) signedNumber() (int64, bool) {
	if p.position >= len(p.tokens) {
		return 0, false
	}
	token := p.tokens[p.position]
	p.position++
	switch token.operator {
	case 0:
		return token.value, true
	case '+':
		return p.signedNumber()
	case '-':
		value, ok := p.signedNumber()
		return -value, ok
	default:
		return 0, false
	}
}

// brokenDownTime is a calendar date and a time of day with no zone.
type brokenDownTime struct {
	year, month, day     int
	hour, minute, second int
}

// scanBrokenDownTime reads `%Y-%m-%dT%H:%M:%S` from the start of text as glibc's strptime does. Input
// after the seconds is ignored, which is strptime's behaviour and the picker's.
func scanBrokenDownTime(text string) (brokenDownTime, bool) {
	scanner := fieldScanner{text: text}
	var parsed brokenDownTime
	steps := []struct {
		target           *int
		lowest, highest  int
		maxDigits        int
		followingLiteral byte
	}{
		{&parsed.year, 0, 9999, 4, '-'},
		{&parsed.month, 1, 12, 2, '-'},
		{&parsed.day, 1, 31, 2, 'T'},
		{&parsed.hour, 0, 23, 2, ':'},
		{&parsed.minute, 0, 59, 2, ':'},
		// strptime allows 60 and 61 for leap seconds; mktime then carries them into the minute.
		{&parsed.second, 0, 61, 2, 0},
	}
	for _, step := range steps {
		value, ok := scanner.number(step.lowest, step.highest, step.maxDigits)
		if !ok {
			return brokenDownTime{}, false
		}
		*step.target = value
		if step.followingLiteral != 0 && !scanner.literal(step.followingLiteral) {
			return brokenDownTime{}, false
		}
	}
	return parsed, true
}

// fieldScanner walks a string one strptime conversion at a time.
type fieldScanner struct {
	text     string
	position int
}

// number reads one numeric field as glibc's get_number does: it skips white space, needs a digit,
// and then takes digits until it has maxDigits of them or one more would pass highest.
func (s *fieldScanner) number(lowest, highest, maxDigits int) (int, bool) {
	for s.position < len(s.text) && isCSpace(s.text[s.position]) {
		s.position++
	}
	if s.position >= len(s.text) || !isDigit(s.text[s.position]) {
		return 0, false
	}
	value := 0
	digitsLeft := maxDigits
	for {
		value = value*10 + int(s.text[s.position]-'0')
		s.position++
		digitsLeft--
		canTakeAnother := digitsLeft > 0 && value*10 <= highest &&
			s.position < len(s.text) && isDigit(s.text[s.position])
		if !canTakeAnother {
			break
		}
	}
	if value < lowest || value > highest {
		return 0, false
	}
	return value, true
}

// literal consumes one character, which must be exactly want.
func (s *fieldScanner) literal(want byte) bool {
	if s.position >= len(s.text) || s.text[s.position] != want {
		return false
	}
	s.position++
	return true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isSign(c byte) bool { return c == '+' || c == '-' }

// isCSpace is C's isspace in the C locale.
func isCSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\v' || c == '\f' || c == '\r'
}

func isAllDigits(text string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		if !isDigit(text[i]) {
			return false
		}
	}
	return true
}
