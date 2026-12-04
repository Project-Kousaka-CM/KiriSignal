# KiriSignal morning handoff

**The tester confirmed linked-device login and chat-list load on the SCH-I535 running Android 4.0.4 (API 15).** The tester reported that import appeared to finish and the handset seemed usable after inserting a SIM. The old banner could remain on “Importing linked-device history” after a successful commit. Comparison of older text and timestamps with the primary and confirmed cellular message delivery are still open.

## Verification summary

For the initial 0.1 release, two independent builds on the same Linux host produced identical signed APKs. Nine app-level ARM tests passed on qemu-arm and on each Android emulator. The upstream suites passed 18 ARM binding tests and 13 host provisioning tests, with one upstream binding test skipped. Each emulator passed two Android UI tests. Lint reported zero errors and six warnings.

## Received stickers in 0.1.5

Incoming messages, sent copies from the primary, and new history imports can display static stickers. Tap a thumbnail to open the sticker at its original dimensions. Transparent edges are preserved. APNG displays a still frame. If a history record has no usable transit attachment, its sticker label and supplied emoji remain in the thread. Prior builds discarded unrecognized sticker records when a history import finished.

For the live check, receive a transparent sticker in a regular thread, inspect it inline, tap to zoom, and reopen it in airplane mode after the first download. Compare with the primary. Sticker sending, pack browsing and animation playback remain open.

## Application ID

Version 0.1.4 uses the ecosystem application ID `sis.kousaka.kirisignal`. Android installs it separately from the `org.kousaka.kirisignal` field-test builds through 0.1.3. The new package starts with its own private storage and requires a fresh link from the primary phone.

## Native skin update

Version 0.1.3 takes the application skin from the ROM’s Android DeviceDefault theme. Message rows retain their incoming and outgoing alignment. The status strip, list dividers, text appearances, input widgets, dialogs and full-screen viewer inherit platform styling.

## History status update

Version 0.1.2 clears the import banner when the local history transaction commits. If the connection changes during import, the banner reflects the current connection state. An import failure has its own status.

## Photo and notification update

The SCH-I535 live observations above apply to 0.1. The standalone 0.1.1 update shows compact previews in the thread. Tap a photo for the full-screen original and use pinch or double tap to zoom. Back returns to the conversation. New history imports can show a historical photo when its transit locator is available and verifiable. A finished 0.1 import discarded the original media records, so upgrading cannot reconstruct missing photos from that import.

In **Menu → Settings → Notification previews**, select **Sender and message** (default), **Sender only**, or **Hide sender and message**. **Message notifications** controls whether new message alerts appear at all. The foreground service keeps its generic status notification.

## Install

[Download the 0.1.5 standalone APK](dist/KiriSignal-0.1.5-armv7-notices.apk). It is 19,244,145 bytes, signed with the same SDK test key as 0.1, and has SHA-256 `aedb650e140492a874d7f624b2767d9058ecbb1c43847421ee0974bf537c7d29`.

Use a handset with Android API 14 or later, a compatible 32-bit ARMv7 userspace, about 63 MiB for the installed APK and extracted engine plus free space for the database and media, a correct clock, and internet access. An existing Signal account on a supported primary is required. For USB installation, enable USB debugging, connect the handset, and run these commands from the project directory with the handset's serial.

```sh
adb devices
serial=YOUR_HANDSET_SERIAL
adb -s "$serial" install -r dist/KiriSignal-0.1.5-armv7-notices.apk
adb -s "$serial" shell am start -n sis.kousaka.kirisignal/.MainActivity
```

Alternatively, copy the APK to the handset, enable installation from unknown sources in Android settings, and open the APK with Package Installer. The APK includes the protocol engine, TLS roots and QR encoder.

## Authorize this secondary device

1. Open KiriSignal on the legacy handset. Tap **Create link code** and leave the displayed QR on screen.
2. On the supported **primary phone**, open Signal settings, choose **Linked devices**, tap the add/link-device control, and scan the QR displayed by KiriSignal.
3. Approve the new linked device on the primary. For the first exchange, choose the option to continue without message history if the primary offers that choice. A later link can exercise history transfer separately.
4. Wait for KiriSignal to open the conversation list and report **Connected**. Confirm that **KiriSignal** appears in the primary phone's linked devices and that a known contact becomes available under **New message**. A displayed QR alone confirms only the unauthenticated connection.
5. If the QR expires, tap **Create link code** for a fresh session. If the primary lists KiriSignal but the handset failed to finish linking, remove that entry on the primary. On KiriSignal use **Settings → Clear local data → Remove** before starting the link again. Clearing data deletes any local messages and unsent queue on that installation.

## Implementation status

| Available in this build | Coverage and limitations |
| --- | --- |
| Native onboarding, local conversation history, contacts and composer, service and notifications | Both emulators exercised onboarding and a cached-thread presentation fixture. The tester saw the live chat list on the handset. Thread updates and notifications await testing. |
| Provisioning, direct authenticated transport, libsignal sessions, queue, receipts, safety numbers and identity changes | Native components and persist/reopen paths passed fixture tests. Production linking succeeded on the test handset. Multi-device fan-out, sender authentication during messaging and delivery await live testing. |
| Contact/storage sync, group revision tracking, group messages, title and member changes | Verify propagation with a test group and validate role restrictions. Group creation, roles beyond the exposed controls and invite-link management have no UI. |
| Attachment upload/download, integrity checks, local media and avatar cache, quotes and reactions | Up to 4 MiB per selected file. One file per send and the first attachment per incoming message. Codec support depends on the handset. |
| Optional linked-device history transfer, incremental storage cursor and deduplication | History import covers standard text, stickers and eligible transit-CDN images. Media-tier-only backfill and complete rendering of edits, reactions, stories and richer message types remain open. Conversations and contacts are paged locally. Large archives can exceed the transfer limits. |
| Local logout, remote revocation handling, network recovery and linked boot restoration | Must be exercised with real credentials. Uncertain sends display **Check delivery**. Compare the primary or recipient before manually retrying. |
| Disappearing and view-once conversations | Private incoming content uses a placeholder. Sending with a known active timer is restricted. Full timer and view-once semantics remain unimplemented. |

There are no primary-device registration or call flows. The application uses private software-backed storage. Anyone with privileged filesystem access may recover account credentials and messages. The runtime limits, permissions, calling feasibility and licensing details are in [COMPATIBILITY.md](COMPATIBILITY.md) and [ROADMAP.md](ROADMAP.md).

## Remaining live checks

1. Compare older standard text and timestamps in a known thread with the primary, and check for gaps or duplicates.
2. Use a consenting contact and an ordinary one-to-one test conversation with disappearing messages off. Send in both directions, compare the primary transcript, check timestamps, and check delivery and read state with the relevant receipt settings enabled. Compare the safety number on both sides.
3. Open the populated thread in airplane mode, queue a new message, leave and reopen the app, then restore networking. Confirm immediate local history, one delivery, and a consistent receipt/transcript. Repeat with the app in the background and check the notification.
4. Reboot the legacy handset while linked. Confirm restoration without another QR and receive a message before reopening the conversation. Compare contact and group changes made on the primary with the local list.
5. In an existing test group, send and receive text, reply and react. Exercise a small JPEG attachment in each direction. Open it again offline. With a group admin's participation, test a rename and a membership change and compare the primary view.
6. After restart, reopen the sampled thread and check for duplicates or missing history. The archive limits are 64 MiB compressed and 128 MiB expanded.
7. Revoke KiriSignal on the primary while the handset is offline, then restore connectivity. Confirm return to onboarding and removal of private cached data. Test explicit **Clear local data** separately after a new link.

Build, automated tests, emulator conditions and repeat commands are in [TESTING.md](TESTING.md). Upstream protocol choices are recorded in [BRIEF.md](BRIEF.md).


## Launcher icon update

Version 0.1.6 replaces the generic speech-bubble launcher icon with the supplied Everaldo Coelho (YellowIcon) artwork. Android uses the supplied 48, 72, 96, 144 and 192 pixel PNGs for mdpi through xxxhdpi resources. Attribution and the LGPL text are included in the third-party notices. The 512 pixel source is retained in `android-icons/`.
