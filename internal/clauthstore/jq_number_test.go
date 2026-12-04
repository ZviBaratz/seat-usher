package clauthstore

import (
	"math"
	"testing"
)

// jq holds a number that overflows at the largest double and prints that. `1e307 * 100` was read
// off jq 1.8.1 on 2026-12-04; a spend amount reaches it through the rounding to cents.
func TestANumberPastTheLargestDoubleIsPrintedAsTheLargestDouble(t *testing.T) {
	const largestDoubleText = "1.7976931348623157e+308"
	rows := map[string]float64{
		largestDoubleText:       math.Inf(1),
		"-" + largestDoubleText: math.Inf(-1),
	}
	for want, value := range rows {
		if got := jqNumberText(value); got != want {
			t.Errorf("jqNumberText(%v) = %q, want %q", value, got, want)
		}
	}
	const amountWhoseCentsOverflow = 1e307
	if got := roundedAmountText(amountWhoseCentsOverflow); got != largestDoubleText {
		t.Errorf("roundedAmountText(%v) = %q, want %q", amountWhoseCentsOverflow, got, largestDoubleText)
	}
}
