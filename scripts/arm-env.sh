# Source from the project root after scripts/toolchain.sh.
export GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=1 CC=$CROSS-gcc CXX=$CROSS-g++
export CGO_LDFLAGS="-L$SIGNAL/target/$TARGET/release -L$TOOLS/zlib/lib"
