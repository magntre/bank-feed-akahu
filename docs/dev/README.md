# Development tooling

Tools run in containers, never directly on the host. Requirements: Docker with
the Compose plugin.

    ./dev check            format, contract, generated code, modules, vet, build and tests
    ./dev go test ./...    any go command
    ./dev buf generate     make gen/ from the contract again

`./dev <tool> [args...]` runs the `go`, `check` or `buf` service from `compose.yaml`,
building its image first when a pin has changed. The repository is mounted
read-write at `/work`, except `.git`, `.github`, `compose.yaml`, `dev`,
`Dockerfile`, `.dockerignore`, `scripts/image.sh`, `scripts/handshake.sh`,
`scripts/handshake-server.js`, `contract`, `.claude` and `.review`,
which are read-only because the host runs or trusts them. `./dev` reads no
`.env` file, so that code in a container cannot write one that chooses what the
next run mounts.

## Pins

`Dockerfile` is the only source of the Go toolchain and of `buf`: each image is on
a `FROM` line, pinned by tag and digest, and `GOTOOLCHAIN=local` stops Go from
downloading another toolchain. To move to a new Go release, change the tag, the
digest and the `go` line of `go.mod` in one pull request. `./dev check` fails
when the three do not name one release. It cannot tell whether a digest is the
right one for its tag, so a reviewer checks that. A Go security release is taken
up promptly. At every release, look at whether it lets the feed connect to
accounting ([ADR 0001](../architecture/adr/0001-one-small-go-program.md)).

## Updates

`.github/dependabot.yml` asks each month for newer modules, images of
`Dockerfile` and actions of the workflow, seven days old or more, with minor and
patch releases grouped and major ones apart. A Go security release does not wait
for it. Who looks after the repository reads each change and merges it when the
checks pass. A module update fails them until `licenses.md` has its new versions,
a new Go image until the `go` line of `go.mod` names it too, and a new generator
of code, a module or the `buf` image, until `gen/` is made again: add that to the
branch of the update. An update that brings a new module or license, or that
breaks something, needs a decision first.

## The contract

What the feed sends to accounting is defined in
[`contract/`](../../contract/README.md), a pinned copy. The Go code made from it
is committed in `gen/`, is not edited by hand, and `./dev check` fails when it is
not what `buf` makes of the copy.

`internal/fakeaccounting` is a stand-in that follows the written behaviour, for
tests. It stores in memory and never answers `held` or `before_start`, which
depend on what a user of the accounting system has done.

## Image

    sh scripts/image.sh

builds the image, checks that the program in it starts, and runs `check` in it
against a fake provider. It runs on the host, as `./dev` does, because it drives
Docker.

The fake (`cmd/fake-provider`, the `fake` stage of `Dockerfile`) serves invented
accounts under the provider's host name on a network without a route out. It makes
its own certificate authority at start and writes the certificate, the
configuration and the invented tokens to a volume that the script removes.

## Handshake with another TLS library

    sh scripts/handshake.sh

starts a server on another TLS library, with ML-DSA-87 certificates, on a network
without a route out, and connects to it with the platform client's TLS settings.
It expects the failure behind
[ADR 0001](../architecture/adr/0001-one-small-go-program.md) (golang/go issue
84060): the server finds no signature algorithm that both sides accept. The
server first connects to itself, so the failure is not one of its certificates
or settings. Its test in `internal/platform` is skipped by `./dev check`.
When a Go release mends this, the script fails and says so: turn the test into
one that expects success. `scripts/image.sh` runs it too, so CI does.

## Vulnerability scan

    ./dev go tool govulncheck -show verbose -test ./...

The scanner looks up the modules and the standard library in the Go team's
database of advisories, which it reads from vuln.go.dev. It exits with 3 when the
code reaches a vulnerable symbol: update the module, or the Go release.

## CI

A run stays within two minutes. A change that adds noticeable time says why in
its pull request. `build` runs `./dev check`, `image` runs `scripts/image.sh`,
and `scan` is the vulnerability scan, which also runs once a day on `main` and
is not a required check.

## Testing

Unit tests first. A test that starts a process or opens a socket is only for
what nothing else can show. `./dev check` runs every test each time and reuses
no earlier result, because a test can depend on the clock or on random input.
