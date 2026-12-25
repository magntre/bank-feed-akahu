# 0004: The feed repeats itself

Status: accepted (2026-12-25)

## Context

The feed delivers every day, reads a longer window now and then to catch late
changes, and keeps nothing on disk. A schedule of the host starts a fresh
program each time, which cannot know when it last read the longer window.

## Decision

`run` stays running: it does a run, waits for the interval and does the next,
one at a time. When each account was last sent and last read long is kept in
memory, and so is a count of the runs, which decides where the next run starts:
all accounts share one run's time, and none may always be last. For the same
reason one account gets at most three minutes of a run. An account is also read
long when the short window no longer reaches back to when it was last sent, so
that an outage shorter than the long window leaves no date unread.

## Consequences

- After a restart every account is read long once. Sending lines again changes
  nothing.
- A failed run does not end the program. What accounting learns about health is
  when the feed last delivered, and the program's output says why it did not.
- `accounts` and `check` still do one pass and end.

## Alternatives considered

- One run per start, with the host's scheduler: it needs a second schedule, or a
  setting per start, for the longer window.
