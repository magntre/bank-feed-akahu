set -eu

release=$(sed -n 's/^go //p' go.mod)
if [ "$(go env GOVERSION)" != "go$release" ] || ! grep -qF "FROM golang:$release-" Dockerfile; then
  echo "the go line of go.mod, the image tag and the image's Go must name one release" >&2
  exit 1
fi

unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
  printf 'gofmt needed:\n%s\n' "$unformatted" >&2
  exit 1
fi

(
  cd contract
  sha256sum --check --strict --quiet SHA256SUMS
  listed=$({ sed 's/^[0-9a-f]*  /.\//' SHA256SUMS; printf './README.md\n./SHA256SUMS\n'; } | sort)
  if [ "$(find . ! -type d | sort)" != "$listed" ]; then
    echo "contract/ holds a file that SHA256SUMS does not list, or lacks one of its own" >&2
    exit 1
  fi
)

generated=$(mktemp -d)
buf generate -o "$generated"
if ! diff -r gen "$generated/gen"; then
  echo "gen/ is not what buf makes of the contract: run ./dev buf generate" >&2
  exit 1
fi

go mod tidy -diff
go mod verify
go vet ./...
go build -o /tmp/ ./...
linked=$(mktemp)
go list -deps -json=Module ./cmd/bank-feed-akahu > "$linked"
go run ./cmd/notices "$(go env GOROOT)" "$(mktemp -d)" < "$linked"
go test -race -count=1 -timeout 1m ./...
