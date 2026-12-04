# seat-usher: one decision program for Claude seats.

# The one pin for the only dev tool outside go.mod. staticcheck needs a newer
# Go than this module's floor, so it is not a go.mod tool.
staticcheck_version := "2026.2.2"

# The most processes and threads the side-by-side run may hold at once, and how
# long it may take. Sized from a measurement: see docs/development.md.
side_by_side_tasks_max := "256"
side_by_side_limit_seconds := "600"

# How long recording the picker's answers may take. The picker's table runs in
# about 80 seconds.
record_limit_seconds := "900"

# Run the tests.
test:
    go test ./...

# Run staticcheck twice: its default checks over everything, and then unused
# code with the tests left out, so that code only a test uses counts as unused.
staticcheck:
    #!/usr/bin/env bash
    set -euo pipefail
    if ! command -v staticcheck >/dev/null 2>&1; then
        echo "just staticcheck needs staticcheck {{staticcheck_version}}:" >&2
        echo "    go install honnef.co/go/tools/cmd/staticcheck@{{staticcheck_version}}" >&2
        exit 1
    fi
    staticcheck ./...
    staticcheck -checks U1000 -tests=false ./...

# The check CI runs: formatting, vet, staticcheck, tests.
check:
    test -z "$(gofmt -l .)"
    go vet ./...
    just staticcheck
    just test

# Compare the Go code with the zsh picker on the same synthetic seats.
# DOTFILES is the root of a checkout that holds the picker. The picker's
# functions can start processes, so the run sits under a task ceiling and a
# time limit; it needs a systemd user manager.
side-by-side DOTFILES:
    SEAT_USHER_REFERENCE_DOTFILES="{{DOTFILES}}" systemd-run --user --scope --quiet --slice-inherit \
        -p TasksMax={{side_by_side_tasks_max}} -p RuntimeMaxSec={{side_by_side_limit_seconds}} \
        go test -count=1 ./...

# Record the picker's answers to its own command-level cases, for the replay
# that runs without the picker. DOTFILES is the root of a checkout that holds
# the picker and its test table. It runs the whole table once, under the same
# ceiling, and replaces testdata/reference only if every row of it passes.
record DOTFILES:
    SEAT_USHER_REFERENCE_DOTFILES="{{DOTFILES}}" SEAT_USHER_RECORD_INTO="{{justfile_directory()}}/testdata/reference" \
        systemd-run --user --scope --quiet --slice-inherit \
        -p TasksMax={{side_by_side_tasks_max}} -p RuntimeMaxSec={{record_limit_seconds}} \
        go test -count=1 -timeout {{record_limit_seconds}}s -run TestRecordTheCommandCases -v ./internal/reference
