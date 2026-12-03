#!/usr/bin/env bash
# Rust and BoringSSL embed source filenames. Give independent builds identical paths.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
native=.tools/signal/pkg/libsignalgo/libsignal
test -f "$native/Cargo.lock" || { echo 'Run scripts/prepare.sh first.' >&2; exit 1; }
cargo_cache=${CARGO_HOME:-$HOME/.cargo}
rustup_cache=${RUSTUP_HOME:-$HOME/.rustup}
go_modules=$(.tools/go/bin/go env GOMODCACHE)
go_cache=$(.tools/go/bin/go env GOCACHE)
mkdir -p "$native/target" .tools/repro-target "$go_cache" "$go_modules"
case ${1:-build} in
    build) step=scripts/build-engine.sh ;;
    test) step=scripts/test.sh ;;
    *) echo "Usage: $0 [build|test]" >&2; exit 2 ;;
esac
base=/tmp/kirisignal-build
exec bwrap --die-with-parent --ro-bind / / --dev-bind /dev /dev --proc /proc --tmpfs /tmp \
    --bind "$root" "$base" --bind "$root/.tools/repro-target" "$base/$native/target" \
    --bind "$cargo_cache" /tmp/kirisignal-cargo --ro-bind "$rustup_cache" /tmp/kirisignal-rustup \
    --bind "$go_cache" /tmp/kirisignal-go-cache --bind "$go_modules" /tmp/kirisignal-go-modules \
    --setenv CARGO_HOME /tmp/kirisignal-cargo --setenv RUSTUP_HOME /tmp/kirisignal-rustup \
    --setenv GOCACHE /tmp/kirisignal-go-cache --setenv GOMODCACHE /tmp/kirisignal-go-modules \
    --setenv SOURCE_DATE_EPOCH 0 --setenv TZ UTC --setenv LC_ALL C --setenv TMPDIR /tmp \
    --chdir "$base" bash "$step"
