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
| golang.org/x/mod | v0.44.0 | BSD-3-Clause | |
| golang.org/x/sync | v0.25.0 | BSD-3-Clause | |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause | |
| golang.org/x/telemetry | v0.0.0-20261209163622-71384a4e5764 | BSD-3-Clause | |
| golang.org/x/tools | v0.54.0 | BSD-3-Clause | |
| golang.org/x/vuln | v1.11.0 | BSD-3-Clause | the vulnerability scanner |
