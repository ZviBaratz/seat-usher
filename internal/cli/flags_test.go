package cli

import (
	"errors"
	"testing"
)

func TestACommandLineIsReadOptionByOption(t *testing.T) {
	invocation, err := Parse([]string{
		"--dir", "/srv/work", "--tenant=t1", "--strict", "--force", "--json", "--explain", "--dry-run",
		"--gate", "--model", "m", "--effort=e", "--est-minutes", "45",
		"--program", "caller", "--pool-table=-", "--account-dir-builder", "/bin/builder", "--",
	}, "seat-usher")
	if err != nil {
		t.Fatalf("a well-formed command line was refused: %v", err)
	}
	want := Invocation{
		Directory: "/srv/work", Tenant: "t1", IsStrict: true, IsForced: true, WantsJSON: true, WantsExplanation: true,
		IsDryRun: true, HasGate: true, Model: "m", Effort: "e", EstimatedMinutes: "45", HasEstimatedMinutes: true,
		Program: "caller", PoolTablePath: "-", BuilderPath: "/bin/builder",
	}
	if invocation != want {
		t.Errorf("the invocation:\n got  %+v\n want %+v", invocation, want)
	}
}

func TestWhatACallerLeavesOutHasADefault(t *testing.T) {
	invocation, err := Parse(nil, "seat-usher")
	if err != nil {
		t.Fatalf("an empty command line was refused: %v", err)
	}
	if want := (Invocation{EstimatedMinutes: "30", Program: "seat-usher"}); invocation != want {
		t.Errorf("the invocation:\n got  %+v\n want %+v", invocation, want)
	}
}

func TestAFaultyCommandLineIsNamed(t *testing.T) {
	rows := []struct {
		arguments []string
		want      string
	}{
		{[]string{"--dir"}, "--dir needs a directory"},
		{[]string{"--dir="}, "--dir needs a directory"},
		{[]string{"--tenant", ""}, "--tenant needs a non-empty value"},
		{[]string{"--profile="}, "--profile needs a non-empty value"},
		{[]string{"--model"}, "--model needs a value"},
		{[]string{"--effort", ""}, "--effort needs a value"},
		{[]string{"--est-minutes"}, "--est-minutes needs a positive integer (got '')"},
		{[]string{"--est-minutes", "0"}, "--est-minutes needs a positive integer (got '0')"},
		{[]string{"--est-minutes=000"}, "--est-minutes needs a positive integer (got '000')"},
		{[]string{"--est-minutes", "-5"}, "--est-minutes needs a positive integer (got '-5')"},
		{[]string{"--est-minutes", "1.5"}, "--est-minutes needs a positive integer (got '1.5')"},
		{[]string{"--est-minutes", "soon"}, "--est-minutes needs a positive integer (got 'soon')"},
		{[]string{"--est-minutes", "9999999999999999999"}, "--est-minutes needs a positive integer (got '9999999999999999999')"},
		{[]string{"--est-minutes=0000000000000000030"}, "--est-minutes needs a positive integer (got '0000000000000000030')"},
		{[]string{"--gate"}, "--gate needs --model and --effort"},
		{[]string{"--gate", "--model", "m"}, "--gate needs --model and --effort"},
		{[]string{"--gate", "--effort", "e"}, "--gate needs --model and --effort"},
		{[]string{"--nope"}, "unknown option: --nope"},
		{[]string{"--strict=1"}, "unknown option: --strict=1"},
		{[]string{"operand"}, "unknown option: operand"},
		{[]string{"--", "operand"}, "unexpected argument: operand"},
		{[]string{"--program"}, "--program needs a name"},
		{[]string{"--pool-table="}, "--pool-table needs a file, or - for standard input"},
		{[]string{"--account-dir-builder", ""}, "--account-dir-builder needs a command"},
	}
	for _, row := range rows {
		_, err := Parse(row.arguments, "seat-usher")
		var usageError *UsageError
		if !errors.As(err, &usageError) {
			t.Errorf("%v: got %v, want a usage error", row.arguments, err)
			continue
		}
		if usageError.Message != row.want {
			t.Errorf("%v:\n got  %q\n want %q", row.arguments, usageError.Message, row.want)
		}
	}
}

func TestTheLongestLaneLengthThatCanBeComputedWithIsRead(t *testing.T) {
	longest := "999999999999999999"
	invocation, err := Parse([]string{"--est-minutes", longest}, "seat-usher")
	if err != nil || invocation.EstimatedMinutes != longest {
		t.Errorf("got %q and fault %v; want the length as written", invocation.EstimatedMinutes, err)
	}
}

func TestAFaultIsPrintedUnderTheNameGivenBeforeIt(t *testing.T) {
	invocation, err := Parse([]string{"--program", "caller", "--nope"}, "seat-usher")
	if err == nil || invocation.Program != "caller" {
		t.Errorf("got program %q and fault %v; want the fault, under the name the caller gave", invocation.Program, err)
	}
}

func TestHelpEndsTheReading(t *testing.T) {
	for _, arguments := range [][]string{{"-h"}, {"--help"}, {"--json", "--help", "--nope"}} {
		invocation, err := Parse(arguments, "seat-usher")
		if err != nil || !invocation.WantsHelp {
			t.Errorf("%v: got help %v and fault %v; want help and no fault", arguments, invocation.WantsHelp, err)
		}
	}
}
