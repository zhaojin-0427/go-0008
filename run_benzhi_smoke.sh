#!/usr/bin/env bash
set -Eeuo pipefail

smoke_dir="$(mktemp -d)"
server_pid=""

cleanup() {
  if [[ -n "$server_pid" ]] && kill -0 "$server_pid" 2>/dev/null; then
    kill "$server_pid"
    wait "$server_pid" 2>/dev/null || true
  fi
  find "$smoke_dir" -type f -delete
  rmdir "$smoke_dir"
}
trap cleanup EXIT INT TERM

binary="$smoke_dir/waterd"
if [[ -x /usr/local/bin/benzhi-app ]]; then
  cp /usr/local/bin/benzhi-app "$binary"
else
  go build -buildvcs=false -o "$binary" ./cmd/waterd
fi
"$binary" -listen 127.0.0.1:18080 -db "$smoke_dir/smoke.db" >"$smoke_dir/server.log" 2>&1 &
server_pid=$!

health=""
for _ in {1..50}; do
  if health="$(curl --silent --show-error --fail http://127.0.0.1:18080/healthz 2>/dev/null)"; then
    break
  fi
  if ! kill -0 "$server_pid" 2>/dev/null; then
    sed -n '1,120p' "$smoke_dir/server.log" >&2
    exit 1
  fi
  sleep 0.1
done
grep -q '"status":"alive"' <<<"$health"

ready="$(curl --silent --show-error --fail http://127.0.0.1:18080/readyz)"
grep -q '"status":"ready"' <<<"$ready"

page="$(curl --silent --show-error --fail http://127.0.0.1:18080/)"
grep -q '城市供水管段隔离复通核验' <<<"$page"

echo "smoke test passed"
