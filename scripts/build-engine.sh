#!/bin/bash
set -eu
cd "$(dirname "$0")/.."
source scripts/toolchain.sh
cd "$SIGNAL"
CC=$CROSS-gcc CXX=$CROSS-g++ HOST_CC=gcc HOST_CXX=g++ cargo build --locked --release -p libsignal-ffi --target "$TARGET"
cd "$ROOT/engine"
source "$ROOT/scripts/arm-env.sh"
mkdir -p "$ROOT/app/src/main/jniLibs/armeabi-v7a"
go build -tags 'netgo osusergo sqlite_omit_load_extension' -trimpath -ldflags '-s -w -linkmode external -extldflags -static' -o "$ROOT/app/src/main/jniLibs/armeabi-v7a/libkirisignal.so" .
