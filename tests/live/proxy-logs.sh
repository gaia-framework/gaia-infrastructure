#!/usr/bin/env bash
set -euo pipefail

# Keep port 3001 empty so the deployed proxy returns a real upstream failure.
repo=$(git rev-parse --show-toplevel)
component="$repo/gitops/components/backend-tls"
image=$(awk '$1 == "image:" { print $2 }' "$component/proxy.yaml")
work=$(mktemp -d)
container=
cleanup() {
  if [[ -n "$container" ]]; then docker rm -f "$container" >/dev/null; fi
  rm -rf -- "$work"
}
trap cleanup EXIT

mkdir "$work/certs"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost \
  -addext subjectAltName=IP:127.0.0.1 -keyout "$work/certs/tls.key" \
  -out "$work/certs/tls.crt" >/dev/null 2>&1
# The unprivileged worker loads this disposable key during the TLS handshake.
chmod 755 "$work/certs"
chmod 644 "$work/certs/tls.key"
container=$(docker run --detach --read-only --tmpfs /tmp --publish 127.0.0.1::8443 \
  --volume "$component/proxy.conf:/etc/nginx/conf.d/default.conf:ro" \
  --volume "$work/certs:/run/gaia-tls:ro" --entrypoint nginx "$image" -g 'daemon off;')
address=$(docker port "$container" 8443/tcp)
for attempt in {1..30}; do
  if curl --silent --output /dev/null --max-time 2 --cacert "$work/certs/tls.crt" "https://$address/ready"; then break; fi
  sleep 1
done
marker="synthetic-$(openssl rand -hex 12)"
status=$(curl --silent --show-error --max-time 5 --cacert "$work/certs/tls.crt" \
  --output /dev/null --write-out '%{http_code}' "https://$address/media/probe?token=$marker")
[[ "$status" == 502 ]] || { echo "Expected HTTP 502, got $status" >&2; exit 1; }
docker logs "$container" >"$work/logs" 2>&1
grep -Fq 'GET /media/probe 502' "$work/logs"
if grep -Fq "$marker" "$work/logs"; then
  echo 'The TLS sidecar logged a signed query parameter' >&2
  exit 1
fi
