# 0003: The contract of bank lines is a pinned copy

Status: accepted (2026-12-25)

## Context

The feed sends through a contract that has its own repository. That repository
holds `.proto` files and pages that describe the behaviour, and no Go code.

## Decision

- The `.proto` file and the pages are copied, unchanged, from one commit into
  `contract/`. The check compares them with recorded sums.
- The Go code is made from the copy with `buf`, committed in `gen/`, and compared
  on every check. The Go package path is given to the generators, so that the copy
  needs no line of its own.

## Consequences

- A build needs no other repository and no `buf`.
- A newer contract arrives only by a pull request here.
- The checks cannot tell whether the copies are those of the commit they name. A
  reviewer does.

## Alternatives considered

- A Go module of the contract repository: it has none.
- A submodule: it brings the whole repository, and a checkout without it cannot
  build.
