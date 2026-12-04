package cli

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// zoneVariable names the zone times of day are printed in.
const zoneVariable = "TZ"

// Seconds in the units a zone's offset is written in.
const (
	secondsPerMinute = 60
	secondsPerHour   = 60 * secondsPerMinute
)

// fixedZonePattern is a zone written as a name and an offset with no daylight-saving rule, such as
// `XXX-3`: the name, then how many hours (and minutes, and seconds) to add to local time to reach
// UTC.
var fixedZonePattern = regexp.MustCompile(`^([A-Za-z]{3,}|<[A-Za-z0-9+-]+>)([+-]?)([0-9]{1,2})(?::([0-9]{2}))?(?::([0-9]{2}))?$`)

// maxZoneFileBytes is the most a compiled zone file may hold and still be read. One is a few
// kilobytes; the bound keeps a TZ that names some other file from being read whole.
const maxZoneFileBytes = 1 << 20

// zoneFrom is the zone a caller's times of day are printed in.
//
// An unset TZ is the machine's own zone and an empty one is UTC, as in the C library. A zone is
// read as a compiled zone file when it is an absolute path, such as `:/etc/localtime`, then by
// name, and then as a name and a fixed offset. A zone written with its own daylight-saving rule
// is not read, and prints as UTC.
func zoneFrom(lookup tuning.Lookup) *time.Location {
	text, isSet := lookup(zoneVariable)
	if !isSet {
		return time.Local
	}
	if text == "" {
		return time.UTC
	}
	name := strings.TrimPrefix(text, ":")
	if zone, isRead := zoneFromFile(name); isRead {
		return zone
	}
	if zone, err := time.LoadLocation(name); err == nil {
		return zone
	}
	parts := fixedZonePattern.FindStringSubmatch(text)
	if parts == nil {
		return time.UTC
	}
	seconds := 0
	for index, unit := range []int{secondsPerHour, secondsPerMinute, 1} {
		if digits := parts[3+index]; digits != "" {
			// The pattern admits digits only, so the text is a number.
			amount, _ := strconv.Atoi(digits)
			seconds += amount * unit
		}
	}
	// The offset is what to add to local time to reach UTC, so a zone east of UTC is written with
	// a minus sign.
	if parts[2] != "-" {
		seconds = -seconds
	}
	return time.FixedZone(strings.Trim(parts[1], "<>"), seconds)
}

// zoneFromFile reads a zone from the compiled zone file at an absolute path, as the C library
// does. It reports false for a name that is not an absolute path, and for a file that is
// missing, unreadable, too large or not a zone.
func zoneFromFile(path string) (*time.Location, bool) {
	if !filepath.IsAbs(path) {
		return nil, false
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	// One byte past the bound is asked for, so that a file over it can be told from one at it.
	content, err := io.ReadAll(io.LimitReader(file, maxZoneFileBytes+1))
	if err != nil || len(content) > maxZoneFileBytes {
		return nil, false
	}
	zone, err := time.LoadLocationFromTZData(path, content)
	if err != nil {
		return nil, false
	}
	return zone, true
}
