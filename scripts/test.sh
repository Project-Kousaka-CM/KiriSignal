#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/toolchain.sh
source scripts/arm-env.sh
test_args=(-tags 'netgo osusergo sqlite_omit_load_extension' -ldflags '-s -w -linkmode external -extldflags -static')
cd engine
go test -c "${test_args[@]}" -o "$TOOLS/engine.test" .
qemu-arm "$TOOLS/engine.test" -test.v
cd "$TOOLS/signal"
go test -c "${test_args[@]}" -o "$TOOLS/protocol.test" ./pkg/libsignalgo
qemu-arm "$TOOLS/protocol.test" -test.v 2>&1 | awk '/^=== RUN|^--- (PASS|FAIL|SKIP)|^PASS$|^FAIL$/ { print }'
