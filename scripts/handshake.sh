set -eu

cd "$(dirname "$0")/.."

image=magntre-bank-feed-akahu:handshake-test
peer_image=magntre-bank-feed-akahu:handshake-peer
run=magntre-bank-feed-akahu-handshake-test-$$

docker build --quiet --tag "$image" --target handshake .
docker build --quiet --tag "$peer_image" --target peer .

clean() {
  docker rm --force "$run" >/dev/null 2>&1 || true
  docker network rm "$run" >/dev/null 2>&1 || true
  docker volume rm "$run" >/dev/null 2>&1 || true
}
trap clean EXIT
trap 'exit 1' INT TERM

docker network create --internal "$run" >/dev/null
docker volume create "$run" >/dev/null
docker run --detach --name "$run" --network "$run" --read-only \
  --volume "$run":/shared:ro "$peer_image" >/dev/null

docker run --rm --network "$run" --volume "$run":/shared \
  --env PEER_ADDRESS="$run":8443 --env PEER_SHARED=/shared \
  "$image" -test.run '^TestAServerOnAnotherTLSLibraryIsStillOutOfReach$' -test.v || {
  docker logs "$run" >&2
  echo "the handshake test failed: its message above says whether this Go release now completes the handshake" >&2
  exit 1
}

logged_line() {
  docker logs "$run" 2>&1 | grep -qx -- "$1"
}

for line in ready 'refused: ERR_SSL_NO_SUITABLE_SIGNATURE_ALGORITHM'; do
  tries=0
  until logged_line "$line"; do
    tries=$((tries + 1))
    if [ "$tries" -gt 50 ]; then
      docker logs "$run" >&2
      echo "the handshake failed, but the server did not log: $line" >&2
      exit 1
    fi
    sleep 0.1
  done
done
echo "the server on the other TLS library still finds no signature algorithm that both sides accept"
