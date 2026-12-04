package reference

import "strings"

// The parts of the fake canary. It is assembled, never written whole, so that a secret scanner
// reading this repository finds nothing shaped like a token.
const (
	canaryPrefix        = "gho_"
	canaryFiller        = "FAKE"
	canaryFillerRepeats = 9
)

// FakeCredentialCanary is a string shaped like a credential and obviously not one. A test plants it
// in a fixture, beside the fields a report quotes, and fails if it comes out anywhere.
func FakeCredentialCanary() string {
	return canaryPrefix + strings.Repeat(canaryFiller, canaryFillerRepeats)
}
