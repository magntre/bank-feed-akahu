# 0002: The provider is verified against the certificate authorities of the host

Status: accepted (2026-12-25)

## Context

The connection to the provider is ordinary public HTTPS, so the program needs a
list of certificate authorities. A list built into the image goes stale until the
image is built again, and is someone else's work to distribute.

## Decision

- The image ships no certificate authorities. The operator mounts the list of the
  host, read-only, at `/etc/ssl/certs/ca-certificates.crt`.
- The program reads that file at the start of a run. When it is missing or holds
  no certificate the run stops with a message that names the path. Nothing else is
  tried, and verification is never switched off.
- The list is used for the provider only. The authority of the platform, for the
  core and accounting, is configured on its own and is never accepted for the
  provider.

## Consequences

- The host's normal updates keep the list current, and an authority that the
  administrator added to the host is trusted for the provider too.
- A container that keeps running sees a replaced list only when the folder is
  mounted. A mount of the single file keeps the old one until the container is
  made again.
- Tests make an authority of their own.
- The fake provider of the image test (`cmd/fake-provider`) listens and writes
  files. It is a tool of the tests, built into an image of its own and not into
  the feed's, so ADR 0001
  still holds for the feed.

## Alternatives considered

- A list in the image: it ages with the image.
