# Changelog

What each release of seat-usher changed. The format is
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.0] - 2026-12-06

The first release. It is a port, to parity, of a seat picker written in zsh: it answers as that
picker does, and [docs/parity.md](docs/parity.md) lists the few inputs on which it differs on
purpose. Nothing runs it in place of the picker yet.

### Added

- **The pick.** Which seat a session should use: the seats a directory may use, by its remotes'
  owners, its place and the default tenant; the pool, then spill, then overflow; the tiers and the
  score; the round-robin ledger under the lock the picker takes; the least-bad seat and the
  refusals.
- **The gate.** Whether a headless lane may start on a seat, and what it would bill.
- **The picker's command line, kept as a contract:** its options, its exit codes, the JSON object
  key for key, the `--explain` table, the report on a pool that is used up, and no credential on
  either stream.
- **Beside the contract,** each something the picker has no word for:
  - `--program NAME`, the name the messages are printed under;
  - `--pool-table FILE`, the pool table as one JSON document, from a file or standard input, with
    the caller's own answer to "which tenant" as its `resolution`;
  - `--account-dir-builder COMMAND` and `--no-account-dir`, for a pick that builds a seat's
    account directory with the caller's builder, or builds none;
  - `--verdict SEAT [--model M]`, the ranker's verdict on one named seat, with no pick;
  - `--json-5h-limit`, which adds `usage.no_five_hour_limit` to the JSON object: whether the
    picked seat's plan has no 5h limit. Without it the object is the contract's;
  - `--version`, which prints the program's name and the version it was built at;
  - a journal, one line of JSON for every run that reaches a pick.

[Unreleased]: https://github.com/ZviBaratz/seat-usher/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/ZviBaratz/seat-usher/releases/tag/v0.1.0
