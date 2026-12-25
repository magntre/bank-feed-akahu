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

go mod tidy -diff
go mod verify
go vet ./...
go build -o /tmp/ ./...
go test -race -count=1 -timeout 1m ./...
