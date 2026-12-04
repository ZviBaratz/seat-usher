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

// The parts of the second fake secret: a value such as a configuration file holds after `api_key =`.
const (
	secretValueFiller  = "fake"
	secretValueRepeats = 10
)

// FakeSecretValue is a string shaped like a secret's value and obviously not one. A test plants it
// beside FakeCredentialCanary, in the files that hold settings.
func FakeSecretValue() string {
	return strings.Repeat(secretValueFiller, secretValueRepeats)
}
