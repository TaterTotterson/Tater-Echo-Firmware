# Tater-native Echo architecture

Tater Echo Firmware makes supported Echo hardware behave like the other
Tater-native satellites: wake detection and audio handling run locally, while
Tater remains the authority for turns, settings, groups, media, and updates.

## Runtime layout

```text
Echo microphones
  -> target-specific capture and beam selection
  -> echo cancellation and signal conditioning
  -> one or two 16 kHz mono wake beams
       |-> microWakeWord only
       |-> openWakeWord only
       |-> NanoWakeWord CNN or GRU only
       |-> MWW + OWW or MWW + NWW agreement
       |-> winning-beam verifier and trainer pre-roll
       `-> winning-beam STT pre-roll, then the locked live beam

Tater
  -> reply/media audio, timers, settings, LED/display state, and OTA
  -> Echo speaker, controls, LED ring, or native Echo display
```

Microphone capture never waits on inference or networking. Wake inference runs
on its own bounded queue; a discontinuity resets the streaming frontend before
scoring continues. Capture batches carry source timestamps, sequence numbers, and producer
generations. Chunk timestamps follow sample position within each batch, with a
bounded clock correction for hardware drift. Lost batches and producer restarts
clear streaming history and invalidate old detector agreement; a sample-progress
watchdog restarts stalled Linux capture. Each array lane retains a bounded
timestamped audio ring.
When a lane crosses, its exact post-AEC/high-pass audio is frozen and used by
the optional STT wake verifier and wake-audio trainer upload. Audio through the
detector's command-boundary estimate is identified as wake pre-roll; audio from
an 80 ms bounded guard before the first threshold-active score in the accepted
window onward is sent to speech recognition with the locked live microphone on
that same acoustic path. Schema-v4 bundles add one detector-independent int8
TFLite `wake_boundary` model. Echo keeps this small model resident and, after
any detector mode accepts, replays the buffered wake audio through it to locate
the acoustic end of the phrase. A threshold-valid result replaces the guarded
estimate and is not constrained by the heuristic rewind cap; missing/older
bundles and inference failures retain the guarded fallback.
The accepted crossing timestamp remains unchanged for verification, beam
selection, and arbitration. Degraded and non-array capture safely retains the
shared mono pre-roll.

For a local wake, `voice.start` advertises `wake_preroll_boundary: 1`. After
Tater acknowledges the turn, the Echo sends the frozen wake pre-roll, an
ordered `voice.audio_boundary` message with `kind: wake_preroll_end`, and then
the buffered/live command audio. Tater may use the pre-boundary frames for
room arbitration and diagnostics, but excludes them from both command
endpointing and speech recognition. The accepted detector-crossing timestamp
remains the verifier anchor, while the marker may precede it by the accepted
detector window and an 80 ms safety guard so an immediate command is not
clipped. In MWW + OWW and MWW + NWW modes, the earlier bounded command boundary
from either agreeing detector wins; the companion can never delay the marker
or move the verifier anchor. This
removes the fixed post-wake pause and avoids sacrificing the first command word
to detector patience. Firmware also keeps capturing while an enforced wake
verifier is pending and atomically transfers that audio into the accepted turn.
Older firmware and older Tater servers retain the previous time-based fallback
during rollout.

## Wake engine

The runtime accepts the model format produced by `Tater-Wake-Words`:

- 16 kHz mono PCM;
- 30 ms feature windows advanced every 10 ms;
- 40 microfrontend features;
- two feature frames per model invocation;
- retained int8 streaming state; and
- manifest thresholds and sliding-window policy, including `tater_native`
  overrides.

`device/internal/wakeword/microwakeword` validates that contract. The native
TFLite Micro runtime is an ARM library loaded through a versioned C ABI. A
missing or incompatible model/runtime disables local wake without preventing
the rest of the satellite from booting.

Trainer bundles can include microWakeWord, an independent openWakeWord ONNX
classifier, and NanoWakeWord CNN/GRU classifiers. All seven Echo targets use the
same pinned Linux/musl ARMv7 ONNX Runtime/XNNPACK path. OWW TFLite is not part
of the release contract.

Tater can select MWW, OWW, or NWW alone, or pair MWW with OWW/NWW for dual
confirmation. Enabled engines run continuously on the same wake beams. In dual
mode their captured crossing timestamps must fall inside a bounded window on
the same lane and physical beam direction before Tater opens the microphone.
Either model may cross first, so agreement adds no replay stage. Single-engine
OWW/NWW modes feed wake arbitration, pre-roll, and the optional STT verifier
directly. They never require both physical beams to agree. An explicitly
enabled but missing or invalid OWW/NWW model fails closed and is visible in
wake telemetry; selecting MWW restores the established MWW-only behavior. The
temporary timer `stop` model stays MWW-only so dismissing a ringing timer
remains immediate.

The built-in Hey Tater choice is a matched bundle containing MWW, OWW,
NWW-CNN, NWW-GRU, the wake boundary, and the verifier profile. It is
embedded in the daemon for OTA-safe installation and also copied by every
factory installer. Custom wake words use the same bundle contract, which
keeps dual mode tied to a single phrase. A compatible boundary or on-device
verifier can run after any single or dual detector mode triggers. The
boundary identifies where the command begins. The verifier checks the
phrase before opening the session. Missing verifier profiles report
**Off** to the controller.

Each installation carries:

```text
/data/local/share/tater/microwakeword/
  libtater_microwakeword.so
  libonnxruntime.so
  melspectrogram.onnx
  embedding_model.onnx
  hey_tater.json
  hey_tater.tflite
  hey_tater.oww.json
  hey_tater.oww.onnx
  hey_tater.nww.cnn.onnx
  hey_tater.nww.gru.onnx
  hey_tater.wake-bundle.json
  stop.json
  stop.tflite
```

Wake engines, models, optional companion classifiers, sounds, sensitivity,
verification policy, and trainer behavior can change live from Tater. A little
over three seconds of each candidate beam remains available to the trainer,
verifier, and STT paths. The final two seconds protect the first command word
while the server acknowledges and arbitrates a wake heard by multiple rooms.

## Shared wake recordings

The optional controller STT check uses audio from the original detector event,
even if confirmation or dispatch is delayed. The independent boundary model
still marks the command start. A single immutable recording supplies the STT
check and the trainer. The controller receives the verification range first
over the existing authenticated WebSocket. Trainer chunks wait for two seconds
of quiet and pause for voice, playback, alarms, model downloads, or OTA.

Echo negotiates streaming version 3 (`TWA3`), which can address a verification
range inside a longer recording. Older controllers use `TWV1` verification
and the original direct trainer upload. The trainer retains its 38-frame
capture window. Verification uses the phrase-aligned range on the selected
audio lane.

## Target integrations

### Biscuit and Radar

Biscuit and Radar boot Tater Linux from recovery on the pinned TECHO5 Dot
hardware platform. The TWRP factory installer saves verified copies of the
unit's boot-critical partitions, combines the unit's TWRP boot header with the
target-matched Linux kernel, writes that image to recovery, and installs the
initial A/B rootfs under cache. The stock system remains available as the
firmware and audio-coefficient donor; it is not the running userspace.

The seven-mic capture, hardware playback reference, two-lane beamformed wake
frontend, seven-microphone steered speech beam, and audio boundaries are documented in
[`biscuit-hardware.md`](biscuit-hardware.md).

### Checkers, Cronos, and Crown

Checkers, Cronos, and Crown run a native Alpine rootfs on target-matched, pinned TECHO5
kernel/rescue platforms. Tater owns audio and BLE directly; `tater-show` owns
framebuffer and touch, and a loopback-only camera helper owns the MediaTek ISP.
The former system partition is an A/B rootfs store, persistent Tater state
remains on userdata, and TWRP stays in recovery.

Checkers and Cronos each expose two live microphone channels followed by two
playback-loopback channels. The live channels are coherently combined and the
first proven loopback becomes the frame-aligned AEC reference. Cronos retains
its separate TAS5805M/MAX98396 speaker controls and GPIO privacy latch rather
than borrowing Checkers' RT5616 route. Crown uses four microphones and four
steering directions. Their
winning beam and pre-roll carry through verification, training, and STT.
Continued chat acquires from the user's speech onset, then freezes steering so
competing dialogue cannot pull pickup toward a new direction.

See [`checkers.md`](checkers.md), [`cronos.md`](cronos.md),
[`crown.md`](crown.md), and their matching factory installer guides.

### Athena

Athena (the 2021 Echo Show 8) runs the pinned TECHO5 v1.6.4 AArch64 mainline
kernel with Tater's shared ARMv7 userspace. Its system partition is the A/B
rootfs store, userdata holds persistent Tater and application slots, and TWRP
remains available. The guarded factory installer preserves the unit's Fire OS
boot backup and injects that unit's TAS5805M tuning into the pinned boot image.

Four 96 kHz S32_LE microphone channels are independently normalized, low-pass
filtered, and decimated 6:1 into the shared 16 kHz pipeline. Hardware captures
show channels 0/3 and 1/2 as opposing left/right groups with a roughly
one-sample span. Athena therefore uses speech-gated relative-delay estimation
to form one coherent adaptive wake beam without inventing an unmapped compass
angle. The accepted vector is frozen for the voice turn; idle, uncertain, and
failed-microphone cases retain the healthy-channel omni path, with independent
AEC state for coherent and omni audio. Playback is band-limited from 48 to
96 kHz for the amplifier's tuning, and the physical privacy latch is mirrored
from the kernel's authoritative `SW_MUTE_DEVICE` state rather than
double-toggled from `KEY_MICMUTE`.

See [`athena.md`](athena.md) and
[`../factory/athena-linux/README.md`](../factory/athena-linux/README.md).

### Rook

Rook (the 2017 Echo Spot) runs Tater Linux with a native 480×480 round display,
touch, on-demand Bluetooth, and a loopback-only camera helper. Its measured PCM22
layout has four microphones followed by two playback-loopback channels. The
microphones form a compact square in front-right, rear-right, rear-left,
front-left channel order.

Rook continuously evaluates four geometry-correct fractional-delay beams and
scores the two strongest with independent microWakeWord state. The accepted
wake beam is held for STT; continued chat reacquires from its own speech onset
through the same path. Its unlocked four-mic mix and four steered paths keep
independent AEC state, and microphone-health fallback excludes failed channels
without inventing a bearing.

See [`../linux/rook/README.md`](../linux/rook/README.md) and
[`../factory/rook-linux/README.md`](../factory/rook-linux/README.md).

## Setup and credentials

An unconfigured Echo starts `Tater-Setup-XXXX`. Its captive portal stores Wi-Fi
and a one-time Tater pairing code. USB pairing is also available during factory
installation. After the first accepted hello, the permanent device credential
is written atomically with mode `0600` and used on later boots.

The native bootstrap lives under `/data/local/etc/tater`. A satellite can
return to setup through Tater or with the supported physical reset gesture:
five quick Mute/Action presses followed by holding the sixth for five seconds.
The same gesture remains active while the captive setup screen is already
running, so submitting bad Wi-Fi or pairing information cannot trap the unit.
Pairing and Wi-Fi state live outside both rootfs and application slots.

## Audio and device behavior

The native protocol supports:

- local wake, pre-roll, continued conversation, barge-in, intercom, optional
  STT wake verification, and trainer samples;
- TTS, announcements, timers, volume, mute, and live wake sounds. Firmware
  advertising `streaming_voice_playback_version: 1` accepts bounded PCM WAV
  streams with a standard length or the `0xFFFFFFFF` unknown-length data
  marker, begins playback before HTTP EOF, and preserves buffered MP3 support;
- a discoverable Sendspin v1 player with PCM/FLAC decoding, encrypted Music
  Assistant sessions, Tater's plaintext transport profile, persistent
  left/right stereo-pair routing, clock correction, and underrun recovery;
- native TTS overlays, local audio scenes, and sample-counted music ducking;
- Tater-selected LED/display animations and tool progress; and
- bounded, explicitly requested BLE discovery batches; and
- active BLE GATT discovery, reads, writes, notifications, indications,
  disconnects, and persistent authenticated six-digit-PIN bonds for services
  such as Meshtastic Core. The PIN is not stored, unpairing removes the bond,
  and all control stays inside the authenticated native satellite connection.

Capabilities are negotiated explicitly. Unknown fields are ignored safely so
mixed firmware versions can remain online during rollout.

### Native display dashboard

Checkers, Cronos, Crown, and Athena share one responsive dashboard renderer
sized for their rectangular panels. Rook uses a dedicated round-safe 480×480 layout with
a large centered clock and weather hero, larger room readings, and the
assistant's live state beside the room name. Every screen target keeps Tater's
selected display theme and provides Home, Climate, Music, Voice, Sat Chat,
Room Vision, and device-status surfaces; Calendar is not part of the native
satellite UI.

Each screen satellite advertises display power-management version 1. Its Tater
popup can set manual brightness, enable smoothed ambient-light auto brightness,
choose the automatic floor, and schedule a daily dim, red-clock, or screen-off
night window. Checkers, Cronos, and Crown read the vendor ALS input, Athena converts
the mainline TCS3400 color channels to lux, and Rook reads its OPT3001 IIO lux
channel. Sensor failure falls back to the selected manual brightness. Rook's
daytime mapping retains its measured readable backlight floor; its scheduled
night modes may deliberately use the lower hardware range.

Tater supplies a compact `display.home` snapshot built from its normalized
integration device registry. Climate controls send room/category/action
requests back to Tater, which validates them and routes them through the owning
integration. The display therefore has no Home Assistant-specific service or
entity logic. Camera imagery remains event-driven through the existing
Awareness notification path rather than becoming a continuously loaded camera
dashboard.

Awareness popups are deliberately modal but never sticky: the first touch
clears the local frame, returns to Home, acknowledges the event sequence, and
temporarily suppresses the remainder of that notification burst. The paired
touch-up is consumed so it cannot accidentally activate a Home control.

Screen targets advertise `screen_notifications_version: 2` for the generic
`display.notification` card contract. Senders may provide `display_label` for
the card heading and `image_fit` as `contain` or `cover`; otherwise the renderer
derives a readable heading from `kind` and applies a layout-appropriate image
fit. `title`, `description`, `source`, priority and TTL remain generic metadata,
while `image_data_b64` plus `image_content_type` carries an inline image through
the existing authenticated satellite connection. Unknown kinds and fields stay
safe, so new Verbas and cores can reuse the card without a firmware-specific
layout or protocol change.

## OTA

Every target uses the same fast application transaction on writable `/data`:
it verifies a deterministic bundle, stages the files into the inactive slot,
then switches the shared active link atomically. Biscuit and Radar bundles
contain the daemon; screen targets also contain the renderer and optional
camera helper. Repeated fast exits or a failed health window restores the
preceding application slot. Releases also publish a target-scoped System OTA.
After the application updater is current, Tater verifies that wrapper and its
embedded rootfs, asks `slotctl` to install it in the inactive root slot, and
reboots into the existing trial/health/rollback path. Kernel, boot, rescue, and
partition-layout changes still require the target-specific USB recovery bundle.

The artifact contract is documented in
[`firmware-releases.md`](firmware-releases.md).

## Validation

Host tests cover the Tater protocol, wake frontend/model golden vectors, audio
state machines, OTA rollback, installer guards, Tater Linux rootfs/factory
assembly, native screen/input packages, Wi-Fi setup, and BLE HCI behavior.
GitHub Actions cross-builds every target and assembles the target-matched Linux
rootfs and installer artifacts.

Hardware release checks still include wake and first-word retention, barge-in,
Sendspin group synchronization, Bluetooth discovery/GATT, physical recovery gestures, clean/cold
boots, a successful OTA, and one deliberate rollback.

## Guardrails

- Never block capture or playback timing on inference or networking.
- Treat models, configuration, downloads, and manifests as untrusted input.
- Keep partition writes target-specific, verified, and recoverable.
- Do not copy boot layouts, mixer settings, mic maps, or root images between
  Echo codenames.
- Compiler or boot-tool changes require a real-device recovery test before a
  release.

## Development

Build the native daemon against the pinned Echo Linux platform and run the
wake runtime and Go tests from the repository checkout.

```sh
linux/dot/build_linux.sh --version v0.0.0-dev --target biscuit \
  --base-rootfs /path/to/techo5-dot-rootfs.tar.gz \
  --platform /path/to/pinned/techo5-dot
(cd device && ./test_microwakeword_runtime.sh)
(cd device && go test -race ./internal/... ./pkg/...)
```

Tagged builds package the daemon, native screen and camera components, and the
Tater Linux root filesystem in GitHub Actions. The platform lock records
the upstream source, downloaded inputs, package versions, and the builder's
multi-architecture manifest digests. Release manifests record the lock hash
and builder digest. Update the lock when adopting a new upstream platform.
[Platform lock](../platforms/tater-echo-linux-lock.json) ·
[Release and OTA contract](firmware-releases.md).

The kernel, boot and recovery sources are maintained in
[Tater Echo Linux](https://github.com/TaterTotterson/Tater-Echo-Linux). GPU
and video helpers, diagnostics, and build provenance are in
[Tater Echo Hardware](https://github.com/TaterTotterson/Tater-Echo-Hardware).
Vendor libraries stay on the device. See the
[porting guide](../porting/README.md) for adding hardware.
