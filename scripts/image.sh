set -eu

cd "$(dirname "$0")/.."

image=magntre-bank-feed-akahu:image-test

docker build --quiet --tag "$image" .

status=0
answer=$(docker run --rm --network none "$image" 2>&1) || status=$?
if [ "$status" -ne 2 ] || ! printf '%s\n' "$answer" | grep -qF 'usage: bank-feed-akahu'; then
  printf 'the image did not print its usage and exit with 2, but with %s:\n%s\n' "$status" "$answer" >&2
  exit 1
fi
echo "the program in the image starts"
