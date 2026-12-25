set -eu

cd "$(dirname "$0")/.."

image=magntre-bank-feed-akahu:image-test
fake_image=magntre-bank-feed-akahu:fake-test
run=magntre-bank-feed-akahu-image-test-$$

docker build --quiet --tag "$image" .
docker build --quiet --tag "$fake_image" --target fake .

status=0
answer=$(docker run --rm --network none "$image" 2>&1) || status=$?
if [ "$status" -ne 2 ] || ! printf '%s\n' "$answer" | grep -qF 'usage: bank-feed-akahu'; then
  printf 'the image did not print its usage and exit with 2, but with %s:\n%s\n' "$status" "$answer" >&2
  exit 1
fi
echo "the program in the image starts"

clean() {
  docker rm --force "$run" "$run-files" >/dev/null 2>&1 || true
  docker network rm "$run" >/dev/null 2>&1 || true
  docker volume rm "$run" >/dev/null 2>&1 || true
}
trap clean EXIT
trap 'exit 1' INT TERM

docker create --name "$run-files" "$image" >/dev/null
held=$(docker export "$run-files" | tar -t)
for file in LICENSE notices/go/LICENSE; do
  if ! printf '%s\n' "$held" | grep -qx "$file"; then
    echo "the image does not carry $file" >&2
    exit 1
  fi
done
echo "the image carries the licences"

docker network create --internal "$run" >/dev/null
docker volume create "$run" >/dev/null
docker run --detach --name "$run" --network "$run" --network-alias api.akahu.io \
  --volume "$run":/shared "$fake_image" /shared >/dev/null

tries=0
until docker logs "$run" 2>&1 | grep -qx ready; do
  tries=$((tries + 1))
  if [ "$tries" -gt 50 ]; then
    docker logs "$run" >&2
    echo "the fake provider did not start" >&2
    exit 1
  fi
  sleep 0.2
done

against_fake() {
  command=$1
  shift
  docker run --rm --read-only --network "$run" --volume "$run":/shared:ro "$@" "$image" "$command" /shared/config.json 2>&1
}

expect() {
  if ! printf '%s\n' "$answer" | grep -qF -- "$1"; then
    printf 'missing "%s" in:\n%s\n' "$1" "$answer" >&2
    exit 1
  fi
}

answer=$(against_fake check --volume "$run":/etc/ssl/certs:ro) || {
  printf 'check failed against the fake provider:\n%s\n' "$answer" >&2
  exit 1
}
expect '3 settled, 1 pending, balance 1234.56 NZD'
expect '-82.05  "Invented grocer"'
expect 'skipped: only NZD accounts are read'

status=0
answer=$(against_fake accounts) || status=$?
if [ "$status" -ne 2 ]; then
  printf 'without certificate authorities the exit status was %s, not 2:\n%s\n' "$status" "$answer" >&2
  exit 1
fi
expect '/etc/ssl/certs/ca-certificates.crt cannot be read'
echo "the program in the image reads the fake provider"

sh scripts/handshake.sh
