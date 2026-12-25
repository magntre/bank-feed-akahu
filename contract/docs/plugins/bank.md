# Bank lines

`magntre.bank.v1`: a plugin that reads a bank account elsewhere hands its lines to the accounting system. The
contract is [`bank.proto`](../../proto/magntre/bank/v1/bank.proto) and this page. An implementation can offer it
without offering anything else of this repository.

How to call, and what holds for every contract here, is in [the index](README.md).

## Scopes

| Scope | Gives | Methods |
|---|---|---|
| `accounting.bank_lines` | handing over what was read from the tenant's bank accounts, which can also change or remove stored lines | `BankService/ImportLines` |

## Binding a bank account to its feed

`bank_account_id` names a bank account of the tenant in the accounting system: a UUID in lower case with its
hyphens, which the operator gives to the caller. Anything else, empty included, names no account and answers
`UNKNOWN_ACCOUNT`. Before the first import the operator binds that account to one caller, the token's `sub`. An
account takes lines from one feed only, because two would mark each other's lines gone. Unbinding also forgets the
last `pulled_at`.

## Methods

### `magntre.bank.v1.BankService/ImportLines`

Stores what the caller read from the bank for one bank account, and answers how many lines met each outcome.

#### The request

| Field | Rules |
|---|---|
| `bank_account_id` | a bank account of the tenant, [as below](#binding-a-bank-account-to-its-feed) |
| `from_date`, `to_date` | required, `YYYY-MM-DD`, both included, `from_date` not after `to_date`. A range may be of any length |
| `pulled_at` | required: when the caller read the lines from the bank, a time |
| `lines` | the settled lines of `from_date`..`to_date`, at most 1,000; may be empty |
| `pending` | optional; at most 500 lines |
| `balance` | optional |

A date, here and in every line, is a day of the calendar written `YYYY-MM-DD`, `1900-01-01` or later.

A time is written as RFC 3339 writes it: `2026-04-01T09:00:00Z`, with seconds up to 59, an optional fraction of at
most nine digits, and `Z` or an offset written `+hh:mm` or `-hh:mm`, such as `+12:00`, with `T` and `Z` in capitals.
Its day is a date as above.

**`lines` is every settled line of `from_date`..`to_date`.** A caller that did not read every page makes no call: a
line that is left out counts as removed by the bank. A range with more than 1,000 lines is split by whole days into
requests that are each complete for their own `from_date`..`to_date`, and `pending` and `balance` go in the last one.
A day with more than 1,000 lines cannot be imported. Each request is stored on its own: a refused one does not undo
those before it.

A request is at most 4 MiB. A larger one answers `RESOURCE_EXHAUSTED`, without a trailer.

#### Lines

| Field | Rules |
|---|---|
| `id` | the bank's ID of the line: 1 to 128 ASCII characters from 0x20 to 0x7E, the space included. No two lines of a request have the same one |
| `previous_id` | optional: the ID the same line had before, when the bank has replaced it. Written as `id` is; empty is the same as absent |
| `date` | `YYYY-MM-DD`, within `from_date`..`to_date` |
| `amount` | see below; not zero |
| `description` | at most 500 Unicode code points, none of them a control character (category Cc); may be empty |

A line's `date` is the date of the transaction as the bank's statement shows it, the booked date where the bank
tells the two apart, so that the same line from a statement file has the same date. A caller that gets an instant
from the bank converts it to a date in the organisation's local time zone, which the caller is configured with.

The caller leaves a line of zero out of `lines`: one that is sent is refused.

A pending line has no ID. Its `date` may be within `from_date`..`to_date` or not, because `pending` is what is
pending now; its `amount` may be zero; its `description` is as a line's. A `balance` is an `amount`, which may be
zero, and `as_of`, the time it held, written as `pulled_at` is, and at most 5 minutes ahead of the accounting
system's clock.

#### Amounts

An amount is a `Money`: `amount` in the currency's smallest unit, as text, `-?(0|[1-9][0-9]*)` within a signed 64-bit
integer, and `currency`. `-0` is zero. Money into the account is positive. A card purchase is negative, and so is the
balance owed on a card. Never read or write it through a floating-point number.

`currency` is the ISO 4217 code of the bank account's currency, such as `NZD`, in lines, pending lines and the
balance alike. It is compared as exact text: anything else, `nzd` or empty included, refuses the request with
`CURRENCY_MISMATCH`.

#### What the accounting system does

The request is stored whole or not at all. Imports of one bank account happen one after another: a second waits
for the first.

| Line | What happens | Counted as |
|---|---|---|
| an unknown ID dated before the account's start date, which the operator sets in the accounting system | not stored: the opening balance holds it | `before_start` |
| an unknown ID that may be a line already stored | stored and held until the user decides | `held` |
| any other unknown ID | stored | `added` |
| a stored line, found as under **IDs**, with the same values | nothing | `known` |
| a stored line, found as under **IDs**, with other values | the new values are kept as a new version | `changed` |

`added`, `known`, `changed`, `held` and `before_start` add up to the lines sent. `gone` is apart from them: the
stored lines this call marked gone. The counts describe this call, so a repeat of a request answers `known` where
the first answered `added` or `held`; no batch key is needed.

**Values.** A line's values are its `date`, `amount` and `description`: a difference in any of them is another value.

**IDs.** An ID belongs to the caller that sent it and to the bank account it was sent for: the same text from another
caller or for another account is another ID. A line may have several. `id` is looked up first. `previous_id` is looked
up only when `id` is unknown, and not for a stored line that another line of the request has already claimed. Every
line with a known `id` claims its stored line first; the others then claim by `previous_id` in date order, and on one
date by `id` compared byte by byte. A new `id` found this way becomes another name of the line. A `previous_id` equal
to `id`, or one that names no stored line, changes nothing. The same `previous_id` may come more than once. Of two
lines of a request whose IDs name the same stored line, the first in date order, and on one date by `id` compared byte
by byte, gives its values and is counted `known` or `changed`; the other is counted `known` and its values are not
kept.

**Changed.** A line that is already matched keeps its match and posting. A different amount or date is shown to
the user as changed at the bank.

**Gone.** A stored line of this feed, dated within `from_date`..`to_date`, is marked gone unless the request keeps
it, by an `id` the line is known by or by the `previous_id` that gives it the request's `id`. A gone line that is not
matched is left out of the accounts; a matched one stays and is flagged. A later request with one of its IDs clears
the mark. A `previous_id` that renames nothing keeps no line.

**Held.** An unknown line may be one already stored when a line of the same bank account that the accounting system
got another way, from a statement file or from a feed bound earlier, has the same date and amount, or when a matched
line of that account marked gone, by this request or an earlier one, has the same amount and a date at most 3 days
away (the bank changed its ID without saying). At most as many lines are held as there are such candidates, taken in
date order, and on one date by `id` compared byte by byte. Each candidate is used once: a held line of this feed that
is still waiting uses up one, a line got another way with its date and amount if there is one, otherwise a matched
gone line of its amount dated at most 3 days before or after it. A held line is left out of the accounts and cannot be
matched until the user says it is the same line, which moves the ID to the stored one, or a different one. With no
candidate, two new lines alike in date and amount are both added.

**Pending** lines, when the field is present, replace the account's pending lines; present and empty removes them.
They change no balance. **Balance:** the one with the latest `as_of` is kept,
whenever it was pulled or arrived, for comparison with the balance the accounting system expects; it changes no
balance. Of two with an equal `as_of`, the later request's is kept.

#### Errors

The trailer `magntre-refusal` holds the reason. Some refusals also name where: `magntre-line`, the line's place in
its list counted from 0 (for `SAME_ID_TWICE` the later of the two), and `magntre-field`, the name of the field. No
error carries a value of the request. A request that breaks several rules is refused for one of them; which one is
not specified.

| Reason | `magntre-line` in | `magntre-field` |
|---|---|---|
| `BAD_LINE`, `SAME_ID_TWICE` | `lines` | yes |
| `BAD_PENDING_LINE` | `pending.lines` | yes |
| `BAD_BALANCE` | | `amount` or `as_of` |
| `CURRENCY_MISMATCH` | `lines` or `pending.lines`, none for the balance | `currency` |

| Status | Reason | When | What the caller does |
|---|---|---|---|
| `INVALID_ARGUMENT` | `BAD_REQUEST` | `from_date` or `to_date` is not a date, `from_date` is after `to_date`, or `pulled_at` is not a time | fixes the request |
| `INVALID_ARGUMENT` | `TOO_MANY_LINES` | more than 1,000 lines | splits the range by whole days; a single day over the limit cannot be imported |
| `INVALID_ARGUMENT` | `BAD_LINE` | a line's `id`, `previous_id`, `date`, `amount` or `description` breaks a rule above | fixes the request |
| `INVALID_ARGUMENT` | `SAME_ID_TWICE` | two lines have the same `id` | fixes the request |
| `INVALID_ARGUMENT` | `TOO_MANY_PENDING` | more than 500 pending lines | fixes the request |
| `INVALID_ARGUMENT` | `BAD_PENDING_LINE` | a pending line's `date`, `amount` or `description` breaks a rule above | fixes the request |
| `INVALID_ARGUMENT` | `BAD_BALANCE` | the balance's `amount` or `as_of` breaks a rule above | fixes the request; for an `as_of` too far ahead, corrects the caller's clock |
| `RESOURCE_EXHAUSTED` | | the request is over 4 MiB | sends a shorter range |
| `NOT_FOUND` | `UNKNOWN_ACCOUNT` | the tenant has no such bank account, also when another tenant has it | fixes its settings |
| `FAILED_PRECONDITION` | `NOT_BOUND` | the account is not bound to this caller | asks the operator to bind it |
| `FAILED_PRECONDITION` | `CURRENCY_MISMATCH` | a currency is not the account's | fixes its settings, or the currency it sends |
| `FAILED_PRECONDITION` | `STALE_PULL` | `pulled_at` is older than that of the last request stored for the account; a refused request does not count. Equal is accepted | reads from the bank again and sends that; a caller whose clock was set back waits until it has passed that time |
| `FAILED_PRECONDITION` | `CLOCK_AHEAD` | `pulled_at` is more than 5 minutes ahead of the accounting system's clock | corrects the caller's clock |

After `ABORTED`, `UNAVAILABLE`, `INTERNAL`, a deadline or no answer at all, sending the request again is safe. A
caller waits longer before each new try.
