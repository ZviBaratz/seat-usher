# seat-usher

One program that answers two questions about a pool of Claude subscription seats:

- **Which seat should this session use?** Given a working directory and a model, it ranks the seats
  that directory may use and names one.
- **May this headless lane start on seat X?** Given a seat, a model and an effort level, it admits
  the lane or refuses it, and says why.

It reads the files [clauth](https://github.com/uwuclxdy/clauth) keeps for its profiles. It never
reads a credential, and it never writes to clauth's directory.

## Status

**Not usable yet.** This is a port in progress, and there is no command to run.

seat-usher replaces a seat picker written in zsh, which has run on its author's machines since
2026-09. The first version is a port to parity: it must answer exactly as that picker does, and any
rule change comes later as its own change. What exists today:

| Part | State |
| --- | --- |
| Reading a seat's usage, login and state | done |
| The ranker's verdict on one seat, for one model | done |
| Scoring, pools, spill and the round-robin ledger | not started |
| The gate (admit or refuse a named seat) | not started |
| The command line and its JSON | not started |

## How parity is shown

The zsh picker is private, so the public tests cannot run it. Three things stand in for it:

1. **Its test table, ported.** Each row of the picker's own acceptance table that covers a finished
   part is a Go test here, with the measurement behind the rule in its comment.
2. **A side-by-side run.** Where the picker is checked out, the same synthetic seats go through it and
   through this code, and every printed field must match. The run is off unless
   `SEAT_USHER_REFERENCE_DOTFILES` names the checkout.
3. **Recorded answers** for the command line, once it exists.

[docs/parity.md](docs/parity.md) lists the few inputs on which this code answers differently on
purpose. Each is pinned by a test from both sides.

## Development

```sh
just check          # formatting, vet, unused code, tests
```

[docs/development.md](docs/development.md) has the rest, including how to run the side-by-side
comparison under a process cap.

Requires Go 1.25 or newer. The module has no dependencies outside the standard library.

## License

MIT. See [LICENSE](LICENSE).
