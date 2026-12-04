package instant

import "testing"

// An instant is printed in UTC whatever zone it was written in, and the year is printed as the C
// library prints `%Y`: with no padding. The last three rows were measured on the zsh picker,
// 2026-12-04, which prints year 1 as `1-01-01T00:00:00Z`.
func TestUTCTextPrintsAnInstantAsThePickerDoes(t *testing.T) {
	rows := []struct {
		name    string
		written string
		want    string
	}{
		{"an instant in UTC is itself", "2099-01-01T00:00:00Z", "2099-01-01T00:00:00Z"},
		{"clauth's own shape loses its fraction and its zone", "2026-12-06T01:59:59.911518+00:00", "2026-12-06T01:59:59Z"},
		{"an instant in another zone is moved to UTC", "2099-01-01T03:00:00+03:00", "2099-01-01T00:00:00Z"},
		{"the last second of year 9999", "9999-12-31T23:59:59Z", "9999-12-31T23:59:59Z"},
		{"year 1 is not padded", "0001-01-01T00:00:00Z", "1-01-01T00:00:00Z"},
		{"year 0 is not padded", "0000-01-01T00:00:00Z", "0-01-01T00:00:00Z"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			epoch, ok := Parse(row.written)
			if !ok {
				t.Fatalf("Parse(%q) names no instant", row.written)
			}
			if got := UTCText(epoch); got != row.want {
				t.Errorf("UTCText of %q = %q, want %q", row.written, got, row.want)
			}
		})
	}
}

// The epoch itself, so that the test above cannot pass on a parser and a printer that are wrong in
// the same way.
func TestUTCTextOfKnownEpochs(t *testing.T) {
	rows := []struct {
		epoch int64
		want  string
	}{
		{0, "1970-01-01T00:00:00Z"},
		{946684800, "2000-01-01T00:00:00Z"},
		{4070908800, "2099-01-01T00:00:00Z"},
		{-1, "1969-12-31T23:59:59Z"},
	}
	for _, row := range rows {
		if got := UTCText(row.epoch); got != row.want {
			t.Errorf("UTCText(%d) = %q, want %q", row.epoch, got, row.want)
		}
	}
}
