# Module licenses

Every module, direct or indirect, is recorded here before it lands, with its
pinned version, its license and, for a direct one, the reason for it.

## Approved licenses

Apache-2.0, MIT, BSD-2-Clause, BSD-3-Clause, ISC. Anything else needs a
decision first. Read the license file of the module at the pinned version.

## Record

One row for each module that `go.mod` requires. A test compares the two, and
fails on a module without a row, a row without a module, another version, a
license that is not approved, a direct module without a reason and any
`replace` line. It does not read license files.

| Module | Version | License | Reason |
|---|---|---|---|
| github.com/magntre/core | v0.0.0-20261225062500-571aa00546e3 | Apache-2.0 | the generated code of the core's API, and in tests its server TLS profile |
| golang.org/x/mod | v0.44.0 | BSD-3-Clause | |
| golang.org/x/net | v0.65.0 | BSD-3-Clause | |
| golang.org/x/sync | v0.25.0 | BSD-3-Clause | |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause | |
| golang.org/x/telemetry | v0.0.0-20261209163622-71384a4e5764 | BSD-3-Clause | |
| golang.org/x/text | v0.45.0 | BSD-3-Clause | |
| golang.org/x/tools | v0.54.0 | BSD-3-Clause | |
| golang.org/x/vuln | v1.11.0 | BSD-3-Clause | the vulnerability scanner |
| google.golang.org/genproto/googleapis/rpc | v0.0.0-20260921155816-b14227669459 | Apache-2.0 | |
| google.golang.org/grpc | v1.86.0 | Apache-2.0 | the platform speaks gRPC |
| google.golang.org/grpc/cmd/protoc-gen-go-grpc | v1.6.2 | Apache-2.0 | makes the gRPC part of `gen/`; not linked into the program |
| google.golang.org/protobuf | v1.36.12 | BSD-3-Clause | the messages of the platform's API and of the contract, and `protoc-gen-go` |

## Tools of the images

`buf` (Apache-2.0) makes `gen/` from the contract. It is copied from its own image,
pinned in `Dockerfile`, into the tools image and is in nothing that is shipped.

## Notices in the image

The image carries the program's licence as `/LICENSE`, the licence and notice
files of Go under `/notices/go`, and those of every module linked into the
program under `/notices/<module>@<version>`. `cmd/notices` copies them while the
image is built. The build and `./dev check` fail when one of them has no licence
file at its root.

## Copied code

Code taken from another project, with the license it came under.

| Here | From | License |
|---|---|---|
| `contract/` | the contract of bank lines, github.com/magntre/contract-accounting at ce688a475d6d, unchanged | Apache-2.0 |
| the server chain check in `internal/platform/tls.go` | `internal/certs/certs.go` of github.com/magntre/core at 571aa00546e3, changed | Apache-2.0 |
