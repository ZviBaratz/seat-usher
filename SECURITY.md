# Reporting a problem

## A credential that leaks

seat-usher's promise is that it never reads a credential and never prints one: not on either stream, not in its journal, and not in a fixture of this repository. It tests that clauth's credential file exists and never opens it. Anything that breaks that promise is a vulnerability: a credential's content in an answer, a message, a journal line or a recorded fixture.

## A vulnerability

So is anything that makes seat-usher write under clauth's directory, run a command other than the account-directory builder it was given and git, or admit a headless lane the gate's rules refuse. Report it privately, through GitHub's "Report a vulnerability" on this repository's Security tab, and not in a public issue.

## What to leave out of a report

Never paste a usage cache, a journal line or a pool table from your machine without reading it first: a seat's name, a tenant's name and a directory can say more than you meant. A reproduction built from the fixture seats under `internal/reference` is the most useful thing to attach.
