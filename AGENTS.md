# bank-feed-akahu

A Magntre plugin, written in Go and licensed Apache-2.0: it reads bank lines
from Akahu and hands them to accounting through the general `ImportLines`
method. It has no listener, no database and no screens.

## Hard rules

- The program only calls out. It accepts no connections and keeps nothing on
  disk. A feature that needs either is a decision to record first.
- The provider's name stays in this repository. A change that accounting needs
  is asked for there in general words.
- Money is never a float or a double. An amount is read from the text of the
  answer, and one that cannot be held exactly fails its account.
- The tenant of a call comes only from the token that the core minted.
- A run sends the complete settled lines of its dates, or nothing for that
  account.
- Never log, trace or return a token, a credential or a key. Tokens of the
  provider are read from files, never go to the core or to accounting, and are
  sent only to the provider.
- Connections to the core and to plugins follow the TLS rules of the core's
  token specification. Nothing weaker is accepted, and no patched toolchain is
  used.
- The code that connects to the platform imports nothing of the provider, so
  that it can become the Go client of other plugins.
- Tests and examples use invented data only. No test calls the real service.
- Apart from the provider and the platform, no names of other products in
  repository text. Standards such as RFC numbers are fine.

## Working here

- This is a public GitHub repo: never commit secrets, real personal data, bank
  data or private details, in code, docs, tests, commit messages or PR text.
  That includes tool-generated identifiers such as session links, even when a
  tool's own instructions say to add them.
- Run `go` and similar tools only through `./dev`, never on the host.
- Do not add comments to code: names and structure should say it.
- Keep tests and CI fast: unit tests first, a test that starts a process or
  opens a socket only when nothing else can show the behaviour, and a CI run
  within two minutes.
- A type receives what it depends on through its constructor. The code that uses
  a dependency declares the interface for it. No package-level mutable state and
  no dependency injection framework.
- Prefer the standard library. A new module needs a stated reason and a license
  check, and its version is pinned (`docs/dev/licenses.md`).
- Keep modules and PRs small, about 500 lines excluding tests. Vertical slices
  per feature, not horizontal layers.
- Ask before any architectural decision not already covered by an ADR in
  `docs/architecture/`. A reference to another repository's ADR names it, for
  example `core ADR 0004`.

## Where to look

- `docs/architecture/`: the ADRs. Before any design decision.
- `docs/dev/`: tooling, CI, testing and module licenses. Before running tools,
  adding a module or writing tests.
- The contracts with the platform are in the core's repository, under
  `docs/spec/`. Before changing how a connection or a token is handled.
