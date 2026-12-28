#!/usr/bin/env bash
# Checks that projects' build scripts are kept apart, in a container with exactly
# the privileges that compose.yaml gives the builder.
set -euo pipefail
cd "$(dirname "$0")/.."
bin=$(mktemp -d)
trap 'rm -rf "$bin"' EXIT
chmod 755 "$bin"
CGO_ENABLED=0 go test -c -o "$bin/sync.test" ./internal/sync
docker run --rm --init --read-only --tmpfs /tmp:exec,size=256m --network none \
  --cap-drop ALL --cap-add CHOWN --cap-add DAC_OVERRIDE --cap-add FOWNER --cap-add SETGID --cap-add SETUID \
  --security-opt no-new-privileges --pids-limit 1024 \
  -e HT_TEST_BUILDER=1 -v "$bin:/test:ro" alpine:3.23 /test/sync.test -test.run TestSeparateUsers -test.v
