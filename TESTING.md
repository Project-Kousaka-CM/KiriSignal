# Verification record

The original handset build was KiriSignal 0.1 (version code 1). Version 0.1.4 (version code 5) adopts the Android application ID `sis.kousaka.kirisignal`. It uses the same signing key as the earlier builds. The build and automated test session took place on 2026-12-03. The live handset results below include the tester’s observations.

## Repository publication

The tester reported satisfactory handset testing of 0.1.5. The original handset APK SHA-256 is `cdf41404521ed5d99e6f87f95d0e7c40466fe9d5176cf498f050adba5817065c`. The repository APK contains expanded third-party notices. A ZIP entry comparison against the handset build confirmed identical DEX, native libraries, manifest, resources and other application payloads. The changed entries were the notice asset and signature records, plus removal of the Gradle checkout metadata. The publication build passed release assembly and Android lint. It was verified offline without reinstalling on the handset.

## 0.1.5 sticker reception and display

The nine application ARM fixture tests passed under qemu-arm. The updated event and transfer fixtures check live and duplicate sticker delivery, preservation of the attachment pointer, the view-once placeholder, history locator and hash, and an emoji label when the backup lacks image data. The binding suite passed 18 tests with one existing skip.

The signed release passed eight offline instrumentation tests across `PhotoAndNotificationTest` and `ConversationTest` on a disposable Android 4.0.2 (API 14) ARM emulator. Synthetic 512 × 512 stickers covered lossless VP8L, lossy VP8 with a separate ALPH chunk, and the default image of an APNG. The tests check transparent, half-transparent and opaque pixels in the persisted thumbnail, full-resolution viewer dimensions, tap and back navigation, downscaling of both WebP forms, and opaque RGB fidelity in the original lossless bitmap. Fixtures use three alpha bands of the same green, generated with Pillow, and ship only in the instrumentation APK.

Two source paths produced byte-identical stripped libwebp JNI libraries. The release manifest specifies API 14 and ARMv7. APK signature schemes v1 and v2 verified. Android lint reported zero errors and six warnings. Live sticker delivery and the physical display still require a field check.

## 0.1.4 package name

The release and instrumentation APKs compiled. The signed release manifest and DEX contain the renamed activity, service and boot receiver. The instrumentation manifest targets `sis.kousaka.kirisignal`. This revision received build and package checks only.

## 0.1.3 native skin

The tester accepted the appearance of 0.1.3 on the stock SCH-I535 running Android 4.0.4. Deeper off-PC field testing is pending.

The instrumentation suite checks the installed activity theme via PackageManager and compares the rendered incoming and outgoing message text colors and sizes with the running ROM’s medium text appearance. All six instrumentation tests passed on both the API 14 and API 15 ARM emulators. ADB upgraded the stock SCH-I535 in place, confirmed version code 4, and verified MainActivity was resumed and focused. The stock SCH-I535 framework resource table maps its DeviceDefault button background to Samsung’s `tw_btn_default_holo_dark` drawable.

## 0.1.2 import-status regression

A native fixture forces SQLite to roll back the last stage of import and checks the failure event. It then retries the same staged data, verifies the committed messages, and checks that the engine clears progress and refreshes the conversation list. The Android test exercises the banner during import, reconnect, successful completion and activity redraw. All five instrumentation tests passed on each of the Android 4.0.2 and 4.0.4 ARM emulators with the signed release APK.

## 0.1.1 update

Four Android instrumentation tests ran on each of the API 14 and 15 ARM emulators. The photo test places a 1200 × 600 image in the private attachment cache, waits for an inline thumbnail before tapping, checks its aspect ratio and caption, opens the original in the full-screen viewer, and returns to the thread. The notification test checks each disclosure level against Android’s rendered notification, the enable switch, and persistence after reopening Settings. Both use synthetic content. The updated native suite exercised historical photo import, authenticated downloads using either supported digest type, cache reuse and rejection of modified attachments and hashes. The standalone APK verified for API 14 and two release packaging runs produced the same digest. Physical observations below apply to 0.1.

## Initial release verification

| Layer | Result | What ran |
| --- | --- | --- |
| Android build | Passed | Debug, release, instrumentation APK and Android lint. Lint reported 0 errors and 6 warnings concerning synchronous preference commits and left/right layout gravity. |
| APK contents and signing | Passed | Minimum SDK 14, target SDK 22, ARMv7 only. The packaged engine is a static ELF executable. The release APK validates with Android-compatible v1 and v2 signatures. The v1 verifier warns about two AGP bookkeeping entries under META-INF. |
| Packaging repeatability | Passed on this machine | Two independent project directories built the ARM libsignal archive and executable using the canonical native build. The native executable was byte-identical (SHA-256 `4b65e1f07a9e06b6dc6350afb5dcc37a231cc571ec1c7dfcdf4164558f8e2eb3`). The Gradle wrapper built both releases, including one with all tasks forced. Using the same SDK signing key produced the initial APK digest `7d35768dc1f8b627f9d373e99fdee2ad1c8b7715381b6b2435bda20bbf4d2f25`. These checks used the same Linux host and pinned tool versions. |
| Native app suite | 9 passed on each of three runners | ARM Linux user emulation, the Android 4.0.2 API 14 ARM system emulator, and the Android 4.0.4 API 15 ARM system emulator. Local test peers, temporary databases and generated ephemeral test identities. |
| Upstream protocol and crypto | 18 passed, 1 skipped on ARM | Pinned libsignalgo tests run with qemu-arm. The upstream suite skips TestSessionCipherWithBadStore. Fingerprints, key operations, session cipher, group cipher, sealed sender and HKDF were among the passes. |
| Reference provisioning cipher | 13 passed on host | Pinned Rust libsignal-provisioning tests including known answers, tampering, padding and low-order public key checks. |
| Installed Android release APK | Passed on both system emulators | Installed the exact handoff APK. A presentation fixture exercised the cached conversation list, thread navigation, incoming and queued bubbles, and composer without credentials. Onboarding instrumentation launched the activity, tapped Create link code, waited for the code image, tapped Cancel, and confirmed the app stayed unlinked. This used the real unauthenticated provisioning service. An earlier unscanned session was also left to expire. |
| Physical handset | Install and launch passed | ADB installed the handoff APK on an SCH-I535 running Android 4.0.4 (API 15, ARMv7) and confirmed MainActivity resumed. |
| Authorized production service | Login and chat-list load passed | The tester confirmed linked-device login and that the chat list loaded on the handset. |
| Live message-history import | Appeared to finish, per tester | The 0.1 banner could remain stale. Completeness of older threads and a two-way cellular message exchange still need direct verification. |

## What the KiriSignal tests exercise

- **TestProvisionCipher** uses an independently constructed Signal provisioning envelope with the native receiver. It checks decryption and rejection of corrupt input.
- **TestProvisionAndRestore** drives a simulated provisioning WebSocket peer, exchanges protobuf requests and responses and completes the secondary link on a local fixture. It covers numberless and PNI-bearing fixtures. Mismatched account IDs and assignment of the primary ID roll back without a persisted device. It checks persisted device credentials, identities and prekeys after reopen, then exercises local chat queries, queue interruption, duplicate delivery, reactions, deletion and staged history import.
- **TestTransportTrust** negotiates TLS 1.3 with a valid test certificate, then checks rejection of a mismatched hostname and an untrusted CA.
- **TestSessionAcrossRestart** exchanges a PQ prekey message between generated devices, reopens the SQLite store, continues the ratchet and checks replay and changed-identity handling.
- **TestOfflineWait** exercises offline gating, cancellation and restoration of network availability.
- **TestMediaIntegrityAndCache** serves an encrypted attachment from a local test endpoint, checks the verified plaintext and repeat cache hit, and rejects altered ciphertext.
- **TestCoalesce** checks duplicate suppression for queued work.
- **TestGroupReceipts** exercises two intended group recipients, an unrelated sender, duplicate acknowledgements and late delivery after read. The whole-message state advances when every addressed recipient reaches that state.
- **TestCachedPagination** opens three local pages with 101 conversations and 101 messages sharing a timestamp. It checks every row is reachable exactly once.

The API 14 Goldfish image runs kernel 2.6.29. Its fresh AVD started without sufficient kernel entropy. The test harness added 64 bytes from the host OS random source to the disposable emulator's entropy pool. There is no entropy injector in the app. The API 15 emulator ran without that intervention. Cold boot and entropy readiness on the physical handset are still acceptance items.

## Reproduction

Set Android SDK location via `ANDROID_HOME` or an untracked `local.properties`. Build prerequisites are in [COMPATIBILITY.md](COMPATIBILITY.md). Packaging the included engine and running lint require the Android SDK and Gradle dependencies.

```sh
./gradlew :app:assembleRelease :app:assembleDebugAndroidTest :app:lintDebug
sha256sum app/build/outputs/apk/release/app-release.apk
"$ANDROID_HOME/build-tools/34.0.0/apksigner" verify --min-sdk-version 14 --verbose app/build/outputs/apk/release/app-release.apk
```

For a source rebuild matching the handoff engine, use a Linux x86-64 build host with Rustup, Bubblewrap (bwrap), qemu-arm and the documented prerequisites. The initial setup needs network access. The canonical build mounts independent source and tool caches at stable paths because Rust and BoringSSL embed filenames.

```sh
./scripts/prepare.sh
./scripts/build-webp.sh
./scripts/reproducible-engine.sh
./scripts/reproducible-engine.sh test
./gradlew :app:assembleRelease
( source scripts/toolchain.sh && cd "$SIGNAL" && cargo test --locked -p libsignal-provisioning --lib )
```

To repeat the system tests, use a disposable, unlinked ARMv7 emulator and set `serial` to its explicit adb serial. The app and the test package must have the same signer. The native fixtures require no live service. The onboarding UI test requires access to Signal's provisioning service and leaves the emulator unlinked.

```sh
adb -s "$serial" shell mkdir -p /data/local/tmp/ksdata
adb -s "$serial" push .tools/engine.test /data/local/tmp/ks-engine-test
adb -s "$serial" shell chmod 755 /data/local/tmp/ks-engine-test
adb -s "$serial" shell 'cd /data/local/tmp/ksdata && TMPDIR=/data/local/tmp/ksdata /data/local/tmp/ks-engine-test -test.v'
adb -s "$serial" install -r dist/KiriSignal-0.1.5-armv7-notices.apk
adb -s "$serial" install -r app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
adb -s "$serial" shell am instrument -w sis.kousaka.kirisignal.test/android.test.InstrumentationTestRunner
```

The conventional native development commands are `scripts/build-engine.sh` and `scripts/test.sh`. These also passed from a fresh project directory. Build-directory paths can change their binary digest.

The remaining production and lifecycle tests are ordered in [HANDOFF.md](HANDOFF.md).

## 0.1.6 launcher icon

Release assembly and Android lint passed with the five launcher density assets. The release manifest remains package `sis.kousaka.kirisignal`, minimum SDK 14, ARMv7. The APK was not installed on a physical handset.
