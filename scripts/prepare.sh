#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
mkdir -p .tools/downloads
fetch() {
    local url=$1 name=$2 sum=$3 archive=".tools/downloads/$2"
    if [[ ! -f "$archive" ]]; then
        curl --fail --location --retry 3 "$url" -o "$archive.part"
        mv "$archive.part" "$archive"
    fi
    echo "$sum  $archive" | sha256sum --check
}
apply_once() {
    local dir=$1 file=$2
    if ! git -C "$dir" apply --reverse --check "$root/$file" 2>/dev/null; then
        git -C "$dir" apply "$root/$file"
    fi
}
if [[ ! -x .tools/go/bin/go ]]; then
    fetch https://go.dev/dl/go1.27.4.linux-amd64.tar.gz go.tar.gz 7226736c2339719cda28fbf3a54d71aa63bcefe376e98cef00034268dab24840
    tar xf .tools/downloads/go.tar.gz -C .tools
fi
apply_once .tools/go patches/go-arm-epoll.patch
apply_once .tools/go patches/go-arm-accept.patch
cross=armv7-eabihf--musl--stable-2025.08-1
if [[ ! -d .tools/$cross ]]; then
    fetch "https://toolchains.bootlin.com/downloads/releases/toolchains/armv7-eabihf/tarballs/$cross.tar.xz" "$cross.tar.xz" 2f3a34458c3a8b961bd09f89669130fcdc4c1dbc6e31ada720527e4ad3741c11
    tar xf ".tools/downloads/$cross.tar.xz" -C .tools
    (cd ".tools/$cross" && ./relocate-sdk.sh)
fi
revision=b2d77b6523ecbdc75cd8735b622e841764216067
sha256sum --check third_party/sources.sha256
if [[ -e .tools/signal/.git ]]; then
    test "$(git -C .tools/signal rev-parse HEAD)" = "$revision"
elif [[ ! -f ".tools/signal/.kirisignal-$revision" ]]; then
    mkdir -p .tools/signal
    tar --strip-components=1 -xf third_party/sources/mautrix-signal.tar.gz -C .tools/signal
    touch ".tools/signal/.kirisignal-$revision"
fi
native=.tools/signal/pkg/libsignalgo/libsignal
native_revision=68ba4f58a6c41553ac31c955d34d961b181e062b
if [[ ! -f "$native/.kirisignal-$native_revision" ]]; then
    mkdir -p "$native"
    tar --strip-components=1 -xf third_party/sources/libsignal.tar.gz -C "$native"
    touch "$native/.kirisignal-$native_revision"
fi
cmp third_party/sources/libsignal.Cargo.lock "$native/Cargo.lock"
apply_once .tools/signal patches/signal.patch
source scripts/toolchain.sh
if [[ $RUSTUP_TOOLCHAIN != stable ]]; then rustup toolchain install 1.100.1 --profile minimal; fi
rustup target add --toolchain "$RUSTUP_TOOLCHAIN" "$TARGET"
if [[ ! -f .tools/zlib/lib/libz.a ]]; then
    fetch https://zlib.net/fossils/zlib-1.3.1.tar.gz zlib.tar.gz 9a93b2b7dfdac77ceba5a558a580e74667dd6fede4585b91eefb60f03b72df23
    tar xf .tools/downloads/zlib.tar.gz -C .tools
    (cd .tools/zlib-1.3.1 && CC="$CROSS-gcc" AR="$CROSS-ar" ./configure --static --prefix="$TOOLS/zlib" && make -j4 && make install)
fi
echo "bba7724e02a997cec38213af77133ee8e24b0d5cf5fa7ecbc16a4fa93f11ee0d  app/libs/zxing-core-3.3.0.jar" | sha256sum --check
sha256sum --check third_party/photo-dependencies.sha256
