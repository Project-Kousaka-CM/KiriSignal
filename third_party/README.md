# Third-party code and attribution

The KiriSignal application is licensed under the GNU Affero General Public License, version 3 only. Each upstream work retains its own terms, copyright holders, exceptions and patent notices. The per-component files are under [licenses](licenses/). The corresponding app source and build scripts for this version are at [Project-Kousaka-CM/KiriSignal v0.1.5](https://github.com/Project-Kousaka-CM/KiriSignal/tree/v0.1.5).

| Component | Use and attribution | Source and notices |
| --- | --- | --- |
| mautrix-signal, including signalmeow and libsignalgo | Signal-facing Go client and Rust FFI bindings by the mautrix-signal contributors, including Scott Weber, Sumner Evans and Tulir Asokan. Upstream source headers and the project's license exceptions are preserved. | [Upstream revision](https://github.com/mautrix/signal/tree/b2d77b6523ecbdc75cd8735b622e841764216067) · [LICENSE and exceptions](licenses/native/mautrix-signal/) |
| libsignal, Signal protocol schemas and parameters | Cryptographic primitives, session handling, group operations, provisioning and protocol data by Signal Messenger, LLC and contributors. The Go client includes generated schemas from Signal Android. | [libsignal revision](https://github.com/signalapp/libsignal/tree/68ba4f58a6c41553ac31c955d34d961b181e062b) · [Android schemas](https://github.com/signalapp/Signal-Android/tree/ac1d5938947be53577de6052db55e2c35c41b85a) · [libsignal acknowledgments](licenses/native/libsignal/acknowledgments/acknowledgments-android.md) · [Signal Android notices](licenses/native/signal-android-schemas/) |
| Rust dependencies and Rust 1.100.1 standard library | Includes Signal's SPQR and boring forks, BoringSSL, original OpenSSL and SSLeay notices, Fiat Cryptography, curve25519-dalek and libcrux. The inventory includes normal and build dependencies for the actual ARM FFI target. | [339-component inventory with versions, authors, licenses and sources](rust-components.json) · [Cargo lock](sources/libsignal.Cargo.lock) · [per-crate notices](licenses/rust/) · [Rust standard library copyrights](licenses/native/rust-1.100.1/COPYRIGHT-library.html) |
| Go 1.27.4 standard library, Go modules and SQLite | The Go Authors and individual module contributors. Includes the go-sqlite3 binding and SQLite 3.54.1 amalgamation, the latter distributed with the SQLite authors' public-domain dedication. | [Go source](https://go.googlesource.com/go/+/refs/tags/go1.27.4) · [Go modules and sums](../engine/go.sum) · [Go module notices](licenses/go/) · [Go notices and patent grant](licenses/native/go-1.27.4/) · [SQLite notice](licenses/native/sqlite-3.54.1/) |
| musl 1.2.5, GCC 14.3 runtime and zlib 1.3.1 | Runtime components from the Bootlin ARMv7 musl toolchain. zlib by Jean-loup Gailly and Mark Adler. | [musl](https://musl.libc.org/releases.html) · [GCC](https://gcc.gnu.org/releases.html) · [zlib](https://zlib.net/fossils/zlib-1.3.1.tar.gz) · [musl copyrights](licenses/native/musl/) · [GCC runtime exception and GPL](licenses/native/libgcc/) · [zlib license](licenses/native/zlib-1.3.1/) |
| libwebp 1.6.0 and Android NDK r16b CPU features | WebP decoder by Google and the WebP authors. ARM runtime feature detection uses AOSP's NDK CPU-features code. Its C source carries a BSD notice in addition to the module NOTICE. | [libwebp](https://github.com/webmproject/libwebp/tree/v1.6.0) · [WebP authors, BSD terms and patent grant](licenses/native/libwebp-1.6.0/) · [CPU-features notices](licenses/native/ndk-r16b-cpufeatures/) |
| ZXing core 3.3.0 | QR encoding by the ZXing authors. Its upstream NOTICE includes Barcode4J and JCommander attributions. | [Tagged source](https://github.com/zxing/zxing/tree/zxing-3.3.0) · [AUTHORS, LICENSE and NOTICE](licenses/java/zxing-3.3.0/) |
| Subsampling Scale Image View 3.10.0 | Native zoomable image viewer, copyright 2018 David Morrissey. | [Tagged source](https://github.com/davemorrissey/subsampling-scale-image-view/tree/v3.10.0) · [License and attribution](licenses/java/subsampling-scale-image-view-3.10.0/) |
| Android Support ExifInterface and Support Annotations 27.1.0 | Android Open Source Project. The artifacts are from Google's Maven repository. | [AOSP release source](https://android.googlesource.com/platform/frameworks/support/+/refs/tags/support-library-27.1.0/) · [Copyright and license files](licenses/java/android-support-27.1.0/) |
| KiriSignal launcher icon | Everaldo Coelho (YellowIcon), via Wikimedia Commons. Licensed under the GNU Lesser General Public License (LGPL). The supplied 48, 72, 96, 144 and 192 pixel variants are used for Android launcher densities. | [Icon attribution and LGPL text](licenses/artwork/icon/) · [Supplied PNG sizes](../android-icons/) |
| Gradle wrapper 8.7 | Gradle wrapper JAR and launcher scripts used for builds. Gradle's own distribution supplies its LICENSE and NOTICE. The Android Gradle Plugin and Android SDK are host build inputs. | [Gradle source](https://github.com/gradle/gradle/tree/v8.7.0) · [Wrapper and Gradle notices](licenses/tooling/) |

## Local modifications and corresponding source

On 2026-12-03 Project Kousaka adapted mautrix-signal provisioning, WebSockets, attachment validation, storage and history sync, group operations and identity handling. Two Go runtime/syscall patches adapt ARM epoll and accept to the tested legacy kernel. The original projects retain attribution in their source files. [KiriSignal patches](../patches/) · [Build scripts with revisions and checksums](../scripts/prepare.sh)

The repository carries upstream source snapshots of mautrix-signal, Rust libsignal, SPQR, partial-default, hpke-rs, hpke-rs-crypto and go.mau.fi/util. These include the copyleft dependencies used by this build. The .crate files are gzip-compressed tar archives. Apply the local patches to the original sources as shown in the build scripts. [Source snapshots](sources/) · [Snapshot checksums](sources.sha256) · [Native build instructions](../TESTING.md)

Cargo resolves registry crates by the versions and checksums in the lockfile. The source for a registry entry is available at `https://static.crates.io/crates/NAME/NAME-VERSION.crate`. Git entries include their exact revisions. Go resolves the versions in `engine/go.mod` with checksums in `engine/go.sum`. Run `go mod download` from the engine directory after preparing its local mautrix-signal replacement.

Signal Desktop and signal-cli informed protocol research. Project Kousaka's KiriGram supplied the chat UI reference. These acknowledgments describe design and research influences. [Protocol research](../BRIEF.md) · [Reference project licenses](licenses/references/)

## Reproducing the notices

After fetching the native build dependencies, run the following from the repository root. The collection step uses Cargo metadata, the ARM Go dependency graph and pinned upstream workspace revisions for crates whose published archive omits its workspace LICENSE. Native and Java component notices, including NDK and Gradle files, are retained in the repository.

```sh
( source scripts/toolchain.sh && source scripts/arm-env.sh && python3 scripts/collect-licenses.py )
python3 scripts/notices.py
python3 scripts/notices.py --check
sha256sum -c third_party/sources.sha256
```
