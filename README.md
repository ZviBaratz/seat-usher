# seat-usher

One program that answers two questions about a pool of Claude subscription seats:

- **Which seat should this session use?** Given a working directory and a model, it ranks the seats
  that directory may use and names one.
- **May this headless lane start on seat X?** Given a seat, a model and an effort level, it admits
  the lane or refuses it, and says why.

It reads the files [clauth](https://github.com/uwuclxdy/clauth) keeps for its profiles. It never
reads a credential, and it never writes to clauth's directory.

## Status

**First release: `v0.1.0`.** The command answers as the zsh picker does, and the picker is still
what picks on its author's machines. The next step runs the two side by side on every real pick,
for a week, before anything is switched over.

```sh
go install github.com/ZviBaratz/seat-usher/cmd/seat-usher@v0.1.0
seat-usher --version
```

seat-usher replaces a seat picker written in zsh, which has run on its author's machines since
2026-09. The first version is a port to parity: it must answer exactly as that picker does, and any
rule change comes later as its own change. What exists today:

| Part | State |
| --- | --- |
| Reading a seat's usage, login and state | done |
| The ranker's verdict on one seat, for one model | done |
| Scoring, pools, spill and the round-robin ledger | done |
| The gate (admit or refuse a headless lane on a seat) | done |
| The command line, its JSON and its journal | done |
| The additions its callers need before they can switch | done |
| A first release, and a build that can say which one it is | done |
| Running beside the zsh picker on every real pick | next |
| Running in place of the zsh picker | not started |

```sh
go run ./cmd/seat-usher --help
```

## How parity is shown

The zsh picker is private, so the public tests cannot run it. Three things stand in for it:

1. **Its test table, ported.** Each row of the picker's own acceptance table that covers a finished
   part is a Go test here, with the measurement behind the rule in its comment.
2. **A side-by-side run.** Where the picker is checked out, the same synthetic seats go through it and
   through this code, and every printed field must match. The run is off unless
   `SEAT_USHER_REFERENCE_DOTFILES` names the checkout.
3. **Recorded answers.** The picker's table was run once with a wrapper around its command, and each
   of its 154 runs was kept whole, with the fixture it ran on. This command is run on every record
   and must give the same exit code and the same two streams, byte for byte. That needs no picker,
   so it runs in CI. The records hold made-up seats and no path of the machine they were made on.

[docs/parity.md](docs/parity.md) lists the few inputs on which this code answers differently on
purpose. Each is pinned by a test, from both sides wherever the picker's side can be pinned.

## Development

```sh
just check          # formatting, vet, staticcheck, tests
```

[docs/development.md](docs/development.md) has the rest, including how to run the side-by-side
comparison under a process cap, how the picker's answers are recorded, and what the journal holds.
[CHANGELOG.md](CHANGELOG.md) lists what each release changed.

Requires Go 1.25 or newer. The module has no dependencies outside the standard library.

Linux only. It reads the machine's load from `/proc` and takes POSIX record locks, and it has been
run and tested nowhere else.

## License

MIT. See [LICENSE](LICENSE).
