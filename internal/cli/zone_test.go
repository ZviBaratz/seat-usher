package cli

import (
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
