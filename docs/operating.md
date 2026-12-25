# Operating

    bank-feed-akahu accounts <configuration file>
    bank-feed-akahu check <configuration file>
    bank-feed-akahu run <configuration file>

`accounts` lists the accounts that each connection's tokens can read, and sends
nothing. It exits with 1 when a connection fails or an account in the file is not
listed, and with 2 when the command or the configuration cannot be used.

One line per account: the id for `akahu_id`, type, currency, status, account
number and name. An arrow names the bank account it feeds. For an id that is not
listed, compare it with the ids above and check the account at Akahu.

    connection "home", tenant "example-tenant"
      acc_example  CHECKING  NZD  ACTIVE  99-0000-0000000-00  "Everyday"  -> bank account "00000000-0000-4000-8000-000000000001"

`check` reads each configured account and shows the window of dates, how many
settled and pending lines it found, the balance and the newest five settled
lines. It sends nothing. Before anything is sent, compare the signs with your
bank: money out should be negative. The sign is taken from Akahu as it is, and
has not been tried against the real service. Accounts that are not in NZD are
skipped, which is not a failure. When the tokens are refused, the other accounts of that connection are
not tried. It exits as `accounts` does.

    connection "home", tenant "example-tenant"
      acc_example -> bank account "00000000-0000-4000-8000-000000000001"
        2026-02-09 to 2026-03-10: 12 settled, 1 pending, balance 250.00 NZD
          2026-03-09  -4.50  "Example cafe"

`run` reads each configured account and sends it to accounting, then waits and
does it again until it is stopped, as under Running it. It cannot reach an
accounting service built on another TLS library yet: Go 1.27.5 does not complete the
platform's TLS handshake with it (golang/go issues 84037 and 84060).

## The file

```json
{
  "time_zone": "Pacific/Auckland",
  "connections": [
    {
      "name": "home",
      "tenant": "example-tenant",
      "app_token_file": "home-app.token",
      "user_token_file": "home-user.token",
      "accounts": [
        {"akahu_id": "acc_example", "bank_account_id": "00000000-0000-4000-8000-000000000001"}
      ]
    }
  ]
}
```

`time_zone` is required: the name of the zone whose dates your bank uses, such
as `Pacific/Auckland`. `window_days` is how many days, today included, are read:
1 to 730, and 30 when it is left out.

`name` is your own label for the connection. `tenant` is the id, at the core, of
the tenant whose accounting gets the lines, and `bank_account_id` the id of the
bank account there. Take both from your installation of the platform. `accounts`
checks neither.

Akahu gives two tokens for your own accounts: the app token, which names the app
and is sent as `X-Akahu-Id`, and the user token, which grants access to the
accounts. Get both from Akahu under your own agreement. If it refuses them, the
command says to reconnect: check that each is in its own file and still valid.

A token file holds one token and nothing else. A relative path starts
at the folder of the configuration file. Both files are read at each run. Keep
them outside any repository, readable only by the user the program runs as,
which in the image is 65532. A message about a token file does not repeat its
path.

`accounts` may be empty until you have the ids. An `akahu_id` is 1 to 128 letters,
digits or underscores. One account feeds one bank account. When Akahu
moves an account to open banking it gets a new id; the old one in this file
still finds it.

## Sending

`run` also needs `core`, and a UUID in lower case with hyphens as each
`bank_account_id`:

```json
"core": {"address": "core:8443", "ca_file": "platform-ca.pem", "secret_file": "core.secret"}
```

`address` is the core's, `ca_file` the certificate authority of your platform
and `secret_file` the secret that the core gave this caller. The last two are
read again for each run, and relative paths start as those of the token files do.
`ca_file` holds certificates in PEM. `secret_file` holds the secret alone, 43
printable ASCII characters.

The core tells the feed where accounting is, so the file names no address of it.

`long_window_days` is how many days the first run reads, and one run every 30
days after that, to catch late changes: from `window_days` to 730, and when it
is left out 90, or `window_days` if that is more. `interval_hours` is how long
from the start of one run to the start of the next: 1 to 168, and 24 when it is
left out. `window_days` must cover more than that time, so that no date falls
between two runs.

An account that was not sent is read long again until it is. So is one that was
last sent so long ago that `window_days` no longer reaches back to that day.
After an outage longer than `long_window_days`, raise that number until the
account has been sent once: older dates are not read otherwise.

Each run prints when it started and ended, and for each account the dates it
sent and what accounting did with the settled lines:

| Count | Lines |
|---|---|
| added | New, and stored. |
| known | Stored already, unchanged. |
| changed | Stored already, with other values now. |
| held | Possibly stored already under another id. A person decides in accounting. |
| before the start | Dated before the account's start date in accounting, so its opening balance holds them. |
| gone | Stored before, and no longer listed by Akahu. |

Pending lines with a zero amount, or more than one request holds, are not sent,
and it says how many. A long range goes in several requests of whole days: when
one fails, the dates before it may already be stored, and no counts are printed
for that account. The next run sends them all again.

## Connecting it

First set up the core and accounting as their own guides say: accounting serves
feeds with `listen`, and the core lists it as the target `accounting`, which has
the scope `accounting.bank_lines`. Then:

1. Make a secret for the feed, as the core's guide says under Credentials, and
   add the feed to the core's configuration: a caller with a name of your choice,
   the digest of the secret, and one grant that lists each tenant of your file.

       {"target": "accounting", "tenants": ["example-tenant"], "scopes": ["accounting.bank_lines"]}

   Put the secret in `secret_file`, delete other copies and have the core
   read its configuration again, as its guide says under Reloading.
2. In accounting, bind each bank account to that name, before the first run:
   `bank feed --tenant <tenant> --account <code> --sub <name>`. `<code>` is
   the code of the account in accounting and `<name>` the caller's name of
   step 1. It prints the `bank_account_id` for your file.
3. Fill in the file, its `core` block included, run `accounts` and `check`, and compare the signs with your
   bank.
4. Start `run`, read its log, and look at what arrived with accounting's
   `bank lines --tenant <tenant> --account <code>`.

### Moving an account to this feed, or from it

An account takes lines from one feed. To change which, stop the old one, remove
its binding with `bank feed --tenant <tenant> --account <code> --unbind`, then
bind the new one and put the id that is printed in `bank_account_id`. Unbinding
forgets the pending lines, the balance and the time of the last pull of the old
feed. Its settled lines stay. Where this feed takes over, its first run
reads `long_window_days`: let that reach back to the last run of the old one,
or the dates between are not read.

A line of the new feed with the date and amount of one that the old feed or a
statement file already brought is held: it is left out of the accounts, so that
it is not counted twice. Say in accounting which it is, with `bank same` or `bank different`, as its guide says. `bank same`
cannot be undone.

## Certificate authorities

The image carries none. Mount the list of the host, read-only, where the program
reads it: `/etc/ssl/certs/ca-certificates.crt`. When it is missing or holds no
certificate, the program names that path and exits with 2. It uses the list for
Akahu only. The host's updates keep it current, and an authority that you added
to the host is trusted for Akahu too.

Each run reads the list at its start. Where the host keeps it at that same path,
mount the folder: a file that the host replaces is then seen through the mount,
which a mount of the single file does not do.

    docker build -t bank-feed-akahu .
    docker run --rm -v /etc/ssl/certs:/etc/ssl/certs:ro -v "$PWD/config:/config:ro" \
      bank-feed-akahu check /config/config.json

Where the host keeps it elsewhere, often at `/etc/pki/tls/certs/ca-bundle.crt`,
mount that file at the path above. A new container, as the command above makes,
sees the file as it is then:

    -v /etc/pki/tls/certs/ca-bundle.crt:/etc/ssl/certs/ca-certificates.crt:ro

The program in the image runs as user 65532, which must be able to read the
mounted files. Make the token files that user's own, in whichever folder you keep
them:

    sudo chown 65532 config/*.token && sudo chmod 400 config/*.token

For `run`, the two files of `core` must be readable by that user too. Keep the
secret readable by that user alone, as the tokens are.


## Running it

`run` stays running. Give its container the configuration, the token files and
the two files of `core`, and a network that reaches Akahu, the core and
accounting:

    docker run -d --name bank-feed --restart unless-stopped --read-only --network <network> \
      -v /etc/ssl/certs:/etc/ssl/certs:ro -v /srv/bank-feed:/config:ro \
      bank-feed-akahu run /config/config.json

A run is stopped after ten minutes, and the next one starts an interval after
the last one started. What a run could not send, the next one reads and sends
again. Each run starts at another connection and account, so that one that takes
long does not keep the same others from being sent. One account gets at most
three minutes of a run. A restart starts with a long run. `run` ends with status 0 when it is
stopped, and with 2 when it cannot start. Docker then starts it again and again,
so read the log once after setting it up. Read `docker logs bank-feed` for the
failures: they do not end the program.

### A daily check instead


`check` does one run and ends. It sends nothing, so a daily `check` only tells
you that the tokens, the accounts and the reading still work. A line of a crontab, for a user that may use Docker,
with the configuration and the token files in `/srv/bank-feed`. `--pull never`
keeps Docker from fetching another image of this name when yours is gone:

    0 6 * * * docker run --rm --pull never --read-only -v /etc/ssl/certs:/etc/ssl/certs:ro -v /srv/bank-feed:/config:ro bank-feed-akahu check /config/config.json >/dev/null

The failures that `check` reports go to the error output, so they still reach you
by whatever cron does with output, often mail. What is thrown away holds account
numbers or bank lines. Keep it out of logs that others read.

The exit status of `accounts` and `check` is 0 when nothing failed, which is also so when no account is
configured or every one is skipped, 1 when a connection or an account
failed, and 2 when the command, the configuration or the certificate list cannot
be used. A crash of the program also gives 2, with a `panic:` or
`fatal error:` message. 125, 126
and 127 come from Docker: the program did not start. A higher status, such as
137, means that it was killed. That may write nothing to the error output, and
then only the exit status shows it, not the line above.

To update, get the new source and build the image again. The source pins the Go
release, so a security fix of Go arrives the same way, and not by building the
old source again.

## When it fails

A failure of one connection or account does not stop the others, except as said
for refused tokens. Its message starts with the connection, the tenant and, for
one account, the Akahu id. Nothing needs to be undone after a failed run: run it
again once the cause is gone.

### Before anything is read, with status 2

| Message | What to do |
|---|---|
| `usage: ...` | Give a command and the path of the configuration file. |
| `long_window_days ...` or `interval_hours ...` | Correct the number, as under Sending. |
| `run needs ...` or `... is not a UUID ...` | Add what `run` needs, as under Sending. |
| `open ...: no such file or directory` or `permission denied` | Mount the folder of the configuration, and let user 65532 read it. |
| `the configuration ...`, `time_zone ...`, `window_days ...`, `connection ...`, `two connections ...` | Correct what the message names in the file. |
| `the certificate authorities at ... cannot be read` or `... holds no certificate` | Mount the list of the host, as under Certificate authorities. |

### A connection or an account, with status 1

| Message | Meaning | What to do |
|---|---|---|
| `the app token file cannot be read`, or `user` | The file is missing or not readable. | Check the path in the configuration, the mount and that user 65532 owns the file. |
| `the app token is not one line of printable ASCII`, or `user` | The file is empty or holds more than the token. | Put the one token in it and nothing else. |
| `the service refused the tokens: reconnect` | Akahu does not accept them. The other accounts of this connection are `not tried`. | Check at Akahu that the connection is still allowed, and replace the token files. |
| `the service keeps limiting the rate of requests` | Too many requests, also after waiting. | Wait for the next run. Run it less often if it repeats. |
| `the service could not be reached` | No answer. | Check the network and name lookup of the host and of Docker. |
| `...: context deadline exceeded` or `context canceled` | A request took over 30 seconds, one account over three minutes, or the run reached its ten minutes or was stopped. Every account still to be read then fails this way. | Run it again. If reading is too long, use fewer `window_days` and `long_window_days`. |
| `...: its name could not be resolved` | Name lookup failed. | Check the DNS that containers get. |
| `...: its certificate is not trusted` | The certificate does not check against the mounted list. | Update the list of the host and check its clock. Look for a proxy that replaces certificates. |
| `the service answered with status N` | Akahu could not serve the request. | Try later. If it stays, look at Akahu's notices. |
| `the answer of the service cannot be used` | The answer is incomplete, repeats itself or is not in the expected form. Nothing of that account or connection is read. | Try later. With many `window_days` or `long_window_days`, use fewer of both: an account may have more pages than are read. If it stays, report it in the issues of this repository, without bank data or tokens. |
| `an amount is not a number that can be held exactly in cents` | An amount has more than two decimals or is too large. The account is not read. | Report it in the issues of this repository, without the real amount. |
| `the service does not list it` | The tokens do not read this account. | Run `accounts`, then correct `akahu_id` or the account at Akahu. |
| `... are one account and both are configured` | The old and the new id of a moved account are both in the file. | Remove one. |
| `not tried, the run has ended` | The ten minutes passed or the run was stopped. | Run it again. Fewer `window_days` and `long_window_days` make it shorter. |

`accounts` says on its normal output when an account in the file is not listed,
or is in the file under both its old and its new id, and exits with 1.

An account that is not in NZD is `skipped`, which is not a failure.

### Sending, with `run`

These do not end the program. The next run tries again.

| Message | What to do |
|---|---|
| `nothing is sent: the certificate authority of the platform ...`, `... the platform's certificate authority holds no certificate`, `... core secret ...` or `... 43 printable ...` | Correct the file that `core` names and let user 65532 read it. |
| `nothing is sent: platform: no address of "accounting" ...` | Check `core.address`, `core.ca_file` and the secret, and that the core grants this caller something at accounting. |
| `... accounting answered FailedPrecondition NOT_BOUND` | Bind the bank account to the feed in accounting. |
| `... accounting answered NotFound UNKNOWN_ACCOUNT` | Check `bank_account_id` and `tenant`. |
| `... accounting answered ... CURRENCY_MISMATCH` | The bank account in accounting is not in NZD. Feed one that is. |
| `... accounting answered ... CLOCK_AHEAD` or `STALE_PULL` | Check the clock of the host, and that only one `run` uses this configuration. A clock that was set back must pass the time of the last stored request. |
| `... accounting answered ...` with another reason | See the refusals in [the contract](../contract/docs/plugins/bank.md). |
| `... feed: <date> holds more than 1000 lines` | Nothing of the account is sent while `window_days` or `long_window_days` reaches that day; `check` does not show this. Lower both until the window, counted back from today, starts after it, and start `run` again. Where no allowed window starts after the day, since `window_days` must cover more than `interval_hours`, wait until the day is older. Bring the dates that the feed then no longer reads into accounting from a statement file, with its `bank import`. |
| `... platform: no token of the core for ...` | Check that the grant holds `accounting.bank_lines` for that tenant. |
