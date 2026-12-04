package instant

import (
	"fmt"
	"time"
)

// UTCText prints an epoch second as the picker prints an instant for a machine or in a sentence that
// other machines read: RFC 3339 in UTC, to the second.
//
// The year is printed as the C library prints `%Y`, with no padding and with its sign, because the
// picker formats through it: year 1 is `1-01-01T00:00:00Z`, not `0001-01-01T00:00:00Z`. clauth never
// writes such an instant, and the parser above still reads one.
func UTCText(epochSeconds int64) string {
	moment := time.Unix(epochSeconds, 0).UTC()
	return fmt.Sprintf("%d-%02d-%02dT%02d:%02d:%02dZ",
		moment.Year(), int(moment.Month()), moment.Day(), moment.Hour(), moment.Minute(), moment.Second())
}
