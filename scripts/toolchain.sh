# Source from the repository root.
ROOT=$(pwd)
TOOLS=$ROOT/.tools
CROSS=$TOOLS/armv7-eabihf--musl--stable-2025.08-1/bin/arm-buildroot-linux-musleabihf
TARGET=armv7-unknown-linux-musleabihf
export PATH="$TOOLS/go/bin:$HOME/.cargo/bin:$PATH"
export CC_armv7_unknown_linux_musleabihf=$CROSS-gcc
export CXX_armv7_unknown_linux_musleabihf=$CROSS-g++
export AR_armv7_unknown_linux_musleabihf=$CROSS-ar
export CARGO_TARGET_ARMV7_UNKNOWN_LINUX_MUSLEABIHF_LINKER=$CROSS-gcc
export BINDGEN_EXTRA_CLANG_ARGS_armv7_unknown_linux_musleabihf="--sysroot=$($CROSS-gcc -print-sysroot) -I$($CROSS-gcc -print-file-name=include)"
export RUSTUP_TOOLCHAIN=1.100.1
if [[ $(rustc +stable --version 2>/dev/null) == "rustc 1.100.1 "* ]]; then export RUSTUP_TOOLCHAIN=stable; fi
SIGNAL=$TOOLS/signal/pkg/libsignalgo/libsignal
export CMAKE_TOOLCHAIN_FILE_armv7_unknown_linux_musleabihf="$ROOT/scripts/arm.cmake"
export RUST_LIBC_UNSTABLE_MUSL_V1_2_3=1
