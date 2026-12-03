#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
sdk=${ANDROID_HOME:-}
if [[ -z $sdk && -f local.properties ]]; then
    sdk=$(sed -n 's/^sdk.dir=//p' local.properties)
fi
ndk=${ANDROID_NDK_HOME:-$sdk/ndk/16.1.4479499}
if [[ -f "$sdk/../compat/libncurses.so.5" ]]; then
    export LD_LIBRARY_PATH="$sdk/../compat${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
fi
archive=.tools/downloads/libwebp-1.6.0.tar.gz
mkdir -p .tools/downloads
if [[ ! -f $archive ]]; then
    curl --fail --location --retry 3 "https://storage.googleapis.com/downloads.webmproject.org/releases/webp/libwebp-1.6.0.tar.gz" -o "$archive.part"
    mv "$archive.part" "$archive"
fi
echo "e4ab7009bf0629fd11982d4c2aa83964cf244cffba7347ecd39019a9e38c4564  $archive" | sha256sum --check
tar xzf "$archive" -C .tools
# Only the decoder and its runtime CPU detection are pulled into this JNI library.
"$ndk/ndk-build" -B -j4 NDK_PROJECT_PATH="$PWD/app/src/main" \
    APP_BUILD_SCRIPT="$PWD/app/src/main/jni/Android.mk" WEBP_SOURCE="$PWD/.tools/libwebp-1.6.0" \
    APP_ABI=armeabi-v7a APP_PLATFORM=android-14 APP_MODULES=kiriwebp \
    NDK_OUT="$PWD/.tools/webp-obj" NDK_LIBS_OUT="$PWD/.tools/webp-libs"
mkdir -p app/src/main/jniLibs/armeabi-v7a
install -m 644 .tools/webp-libs/armeabi-v7a/libkiriwebp.so app/src/main/jniLibs/armeabi-v7a/
