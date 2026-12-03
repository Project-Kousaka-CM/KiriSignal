# KiriSignal

KiriSignal is Project Kousaka's linked-device Signal client for Android 4.0 and later on ARMv7. Link it from an existing Signal account on a supported primary phone. The interface follows the handset's native Android theme.

Version **0.1.5** uses package `sis.kousaka.kirisignal`. The tester accepted the handset build on a Samsung SCH-I535. The published APK has the same application code and resources, with expanded third-party notices. [Standalone APK](dist/KiriSignal-0.1.5-armv7-notices.apk) · [Install, link and check the APK digest](HANDOFF.md)

## Features

- Local conversation history and contacts, an offline send queue, delivery and read receipts, and safety-number verification.
- Group conversations, image and attachment caching, zoomable photos, and incoming stickers with transparent WebP support.
- Optional linked-device history transfer, background reconnection and user-selectable notification previews.

The minimum platform is API 14. Credentials and message state use app-private software-backed storage. View-once and disappearing content have limited handling. Calling and primary-device registration are outside the application scope. [Compatibility and security](COMPATIBILITY.md) · [Feature coverage](ROADMAP.md) · [Test results](TESTING.md)

## Build

Use JDK 17 or 21 and Android SDK Platform 35 with Build Tools 34.0.0. Set `ANDROID_HOME` to the SDK directory, then run the Gradle wrapper from the project root. The repository includes the ARMv7 binaries and Java libraries used for this build.

```sh
python3 scripts/notices.py --check
./gradlew :app:assembleRelease
```

The APK is written to `app/build/outputs/apk/release/app-release.apk`. A local SDK test key signs standalone builds, so a new developer checkout will ordinarily have a different signer. The Go/Rust engine and JNI decoder can also be rebuilt from the pinned sources. [Native build instructions](TESTING.md) · [Architecture](BRIEF.md)

## License and credits

KiriSignal is licensed under the GNU Affero General Public License, version 3 only. It uses mautrix-signal, Signal's libsignal and protocol schemas, and the other upstream projects recorded in the third-party inventory. That inventory includes the upstream authors, fork revisions, local patches, license files, notices and patent grants. [Application license](LICENSE) · [Third-party attribution and corresponding source](third_party/README.md)
