package cli

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// zoneMoment is a moment in a northern winter, so that a zone with a summer rule shows it.
var zoneMoment = time.Unix(sceneMoment, 0)

func TestAZoneIsReadByNameAndThenAsAFixedOffset(t *testing.T) {
	rows := []struct {
		text       string
		name       string
		offsetSecs int
	}{
		{"", "UTC", 0},
		{"UTC", "UTC", 0},
		{":UTC", "UTC", 0},
		{"XXX-3", "XXX", 3 * secondsPerHour},
		{"ABC5", "ABC", -5 * secondsPerHour},
		{"ABC+5", "ABC", -5 * secondsPerHour},
		{"XXX-5:30", "XXX", 5*secondsPerHour + 30*secondsPerMinute},
		{"XXX-5:30:15", "XXX", 5*secondsPerHour + 30*secondsPerMinute + 15},
		{"<+03>-3", "+03", 3 * secondsPerHour},
		{"XXX-3YYY,M3.5.0,M10.5.0", "UTC", 0},
		{"No/Such_Zone", "UTC", 0},
		{"12", "UTC", 0},
	}
	for _, row := range rows {
		zone := zoneFrom(func(string) (string, bool) { return row.text, true })
		name, offset := zoneMoment.In(zone).Zone()
		if name != row.name || offset != row.offsetSecs {
			t.Errorf("TZ=%q: got %s at %d s; want %s at %d s", row.text, name, offset, row.name, row.offsetSecs)
		}
	}
}

func TestAnUnsetZoneIsTheMachinesOwn(t *testing.T) {
	if zone := zoneFrom(func(string) (string, bool) { return "", false }); zone != time.Local {
		t.Errorf("got %v, want the machine's own zone", zone)
	}
}

// compiledZoneReservedBytes is the header's version byte, which is zero in the first version of
// the format, and the fifteen unused bytes after it.
const compiledZoneReservedBytes = 16

// compiledFixedZone is a compiled zone file, in the first version of the format, for a zone that
// has one name and one offset and never changes.
func compiledFixedZone(t *testing.T, name string, offsetSeconds int32) []byte {
	t.Helper()
	var file bytes.Buffer
	file.WriteString("TZif")
	file.Write(make([]byte, compiledZoneReservedBytes))
	// The header's six counts, in its order: UT indicators, standard indicators, leap seconds,
	// transitions, local time types, and the bytes of the names.
	nameBytes := uint32(len(name) + 1)
	header := []uint32{0, 0, 0, 0, 1, nameBytes}
	// The one local time type: its offset, that it is not daylight saving, and that its name
	// starts at the first byte of the names.
	localTimeType := struct {
		OffsetSeconds    int32
		IsDaylightSaving uint8
		NameIndex        uint8
	}{OffsetSeconds: offsetSeconds}
	for _, part := range []any{header, localTimeType} {
		if err := binary.Write(&file, binary.BigEndian, part); err != nil {
			t.Fatalf("writing the compiled zone: %v", err)
		}
	}
	file.WriteString(name)
	file.WriteByte(0)
	return file.Bytes()
}

func TestAZoneGivenAsAnAbsolutePathIsReadFromThatFile(t *testing.T) {
	const zoneName, zoneOffsetSeconds = "XST", 5*secondsPerHour + 30*secondsPerMinute
	directory := t.TempDir()
	zoneFile := filepath.Join(directory, "zone")
	notAZoneFile := filepath.Join(directory, "not-a-zone")
	tooLargeFile := filepath.Join(directory, "too-large")
	compiledZone := compiledFixedZone(t, zoneName, zoneOffsetSeconds)
	tooLarge := append(compiledZone, bytes.Repeat([]byte{0}, maxZoneFileBytes)...)
	files := map[string][]byte{zoneFile: compiledZone, notAZoneFile: []byte("XST-5:30\n"), tooLargeFile: tooLarge}
	for path, content := range files {
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
	}

	rows := []struct {
		what       string
		text       string
		name       string
		offsetSecs int
	}{
		{"a zone file's path after a colon", ":" + zoneFile, zoneName, zoneOffsetSeconds},
		{"a zone file's path", zoneFile, zoneName, zoneOffsetSeconds},
		{"a path to a file that is not a zone", ":" + notAZoneFile, "UTC", 0},
		{"a path to a file past the bound", tooLargeFile, "UTC", 0},
		{"a path to a directory", directory, "UTC", 0},
		{"a path to nothing", filepath.Join(directory, "missing"), "UTC", 0},
	}
	for _, row := range rows {
		zone := zoneFrom(func(string) (string, bool) { return row.text, true })
		name, offset := zoneMoment.In(zone).Zone()
		if name != row.name || offset != row.offsetSecs {
			t.Errorf("%s: got %s at %d s; want %s at %d s", row.what, name, offset, row.name, row.offsetSecs)
		}
	}
}
