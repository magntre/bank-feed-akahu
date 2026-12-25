# 0001: The feed is one small Go program

Status: accepted (2026-12-25)

## Context

Bank lines reach accounting through a general method, `ImportLines`, that knows
nothing about where they come from. What reads them from a particular provider
is a plugin of its own, one repository for each provider. This one is for Akahu.
It holds tokens that can read bank accounts, so the less it does the better.

## Decision

- It is written in Go and built as one static program in a small image.
- It uses the standard library as far as it can, and gRPC as the core does.
- It only calls out: to the provider, the core and accounting. It has no
  listener, no database and no screens.
- It may use the core's Go module, pinned to a commit, for the code of the
  core's API and for tokens. The connecting side of the platform's TLS rules and
  the minting of tokens are written here, in a package that imports nothing of
  the provider, so that it can move out and serve other Go plugins.

## Consequences

- Go 1.27.5 cannot complete the platform's handshake with some TLS libraries
  (core ADR 0004, golang/go issues 84037 and 84060), among them the one
  accounting is built on. Until a Go release fixes this, the feed is built and
  tested against a stand-in of accounting written in Go. No patched toolchain is
  used and nothing weaker is accepted.
- What accounting learns about health is when the feed last delivered. There is
  nothing on this side to query.

## Alternatives considered

- TypeScript, like accounting: it can connect to accounting today, but brings a
  runtime and many packages into a program that holds bank tokens.
- A generic feed plugin with a provider inside it: the provider's shape would
  decide the general one.
