# Configuration

    bank-feed-akahu accounts <configuration file>
    bank-feed-akahu check <configuration file>

`accounts` lists the accounts that each connection's tokens can read, and sends
nothing. It exits with 1 when a connection fails or an account in the file is not
listed, and with 2 when the command or the configuration cannot be used.

One line per account: the id for `akahu_id`, type, currency, status, account
number and name. An arrow names the bank account it feeds. For an id that is not
listed, compare it with the ids above and check the account at Akahu.

    connection "home", tenant "example-tenant"
      acc_example  CHECKING  NZD  ACTIVE  99-0000-0000000-00  "Everyday"  -> bank account "example-account"

`check` reads each configured account and shows the window of dates, how many
settled and pending lines it found, the balance and the newest five settled
lines. It sends nothing. Before anything is sent, compare the signs with your
bank: money out should be negative. The sign is taken from Akahu as it is, and
has not been tried against the real service. Accounts that are not in NZD are
skipped, which is not a failure. When the tokens are refused, the other accounts of that connection are
not tried. It exits as `accounts` does.

    connection "home", tenant "example-tenant"
      acc_example -> bank account "example-account"
        2026-02-09 to 2026-03-10: 12 settled, 1 pending, balance 250.00 NZD
          2026-03-09  -4.50  "Example cafe"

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
        {"akahu_id": "acc_example", "bank_account_id": "example-account"}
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
mounted files. Make the token files that user's own:

    sudo chown 65532 config/*.token && sudo chmod 400 config/*.token

