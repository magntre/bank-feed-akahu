# bank-feed-akahu

A [Magntre](https://github.com/magntre/core) plugin that reads the lines of your
bank accounts from Akahu and hands them to accounting through its general
`ImportLines` method. It is one small program with no listener, no database and
no screens.

Status: early development. It lists your accounts at Akahu, shows you their lines
and sends them to accounting, but cannot yet reach an accounting service that
is built on another TLS library, because Go 1.27.5 does not complete the
platform's TLS handshake with it. To set it up and run it, see
[docs/operating.md](docs/operating.md).

## Your own agreement with Akahu

Everyone who runs this program needs their own agreement with Akahu, and their
own tokens from it. This project is not connected with Akahu, is not endorsed by
it and gives no one a right to use its service. Read its terms yourself and
decide whether your use is allowed.

## Development

You need Git and Docker with the Compose plugin. Every tool runs in a container:

    ./dev check

See [docs/dev/](docs/dev/README.md). The decisions behind the design are in
[docs/architecture/](docs/architecture/README.md).

## License

[Apache License 2.0](LICENSE).
