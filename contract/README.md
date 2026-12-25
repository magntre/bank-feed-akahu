# The contract of bank lines

`proto/` and `docs/` here are copies, unchanged, of the same paths in
[magntre/contract-accounting](https://github.com/magntre/contract-accounting) at
commit

    ce688a475d6dddb77821a3ff93045249548f22613a5fdb4772cc5cc223fc179c

Apache-2.0. A change that the feed needs is asked for there, never made here.
The index page links to how the contracts may change, which is in the README of
that repository and is not copied.

To take a later commit, copy the same files from it, write it above, make
`SHA256SUMS` again in this folder with `sha256sum`, and run
`./dev buf generate`.

`./dev check` fails when a copy differs from `SHA256SUMS` or a file is here that
is not listed. That catches a change made by mistake. It does not reach the other
repository, so a reviewer of a new commit compares the copies with it.
