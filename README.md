<p align="center">
  <img src="images/tater-echo-firmware-logo.png" alt="Tater Echo Firmware" width="560"/>
</p>

<p align="center">
  <a href="https://taterassistant.com"><img alt="Visit Tater Assistant" src="https://img.shields.io/badge/Tater%20Assistant-Visit%20Website-F28C28?style=for-the-badge&logo=googlechrome&logoColor=white" /></a>
  <a href="https://taterwakewords.com/">
    <img alt="Tater Wake Words: browse or request a wake word" src="https://img.shields.io/badge/Tater%20Wake%20Words-Browse%20and%20Request-F28C28?style=for-the-badge&amp;logo=googlechrome&amp;logoColor=white" />
  </a>
</p>

<p align="center">
  <a href="https://github.com/TaterTotterson/Tater-Echo-Firmware/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/TaterTotterson/Tater-Echo-Firmware/actions/workflows/ci.yml/badge.svg" /></a>
  <a href="https://github.com/TaterTotterson/Tater-Echo-Firmware/releases"><img alt="Firmware" src="https://img.shields.io/github/v/release/TaterTotterson/Tater-Echo-Firmware?label=firmware" /></a>
  <a href="LICENSE"><img alt="License: GNU AGPL v3" src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg" /></a>
</p>

Tater Echo Firmware turns supported, unlocked Amazon Echo hardware into native
Tater voice satellites. Wake detection, audio processing, playback, displays,
controls, Bluetooth, and OTA updates run directly on the Echo. Home Assistant
and a separate Echo controller are not required.

**Using Home Assistant?** Install the
[Tater Home Assistant Satellites bridge](https://github.com/TaterTotterson/Tater-Home-Assistant-Satellites)
to connect your Echo directly to Home Assistant as a native Assist satellite.
The bridge README covers installation and pairing; the Tater app does not
need to be installed or running.

Pairing, wake words, and everyday device settings can be managed from
**Tater or the Home Assistant bridge**.

## Supported devices

Only the exact generations and codenames below are supported. Do not use an
installer on a similar-looking Echo from another generation.

| Device | Target | Required unlock | Installed system | Factory | OTA |
|---|---|---|---|---:|---:|
| Echo Dot 2nd Generation (2016), RS03QR | `biscuit` | amonet-biscuit v2.0.0 | Tater Linux | Yes | Yes |
| Echo 2nd Generation (2017), XC56PY | `radar` | amonet-radar v1.0.0 | Tater Linux | Yes | Yes |
| Echo Show 5 1st Generation (2019), H23K37 | `checkers` | amonet-checkers v2.0.1+ | Tater Linux | Yes | Yes |
| Echo Show 5 2nd Generation (2021), C76N8S | `cronos` | amonet-cronos v2.0.1 | Tater Linux | Yes | Yes |
| Echo Show 8 1st Generation (2019), C7H6N3 | `crown` | amonet-crown v2.0.1+ | Tater Linux | Yes | Yes |
| Echo Show 8 2nd Generation (2021), A8H3N2 | `athena` | saiyaku-athena, Fire OS 7080 | Tater Linux | Yes | Yes |
| Echo Spot 1st Generation (2017), VN94DQ | `rook` | amonet-rook v2.0.0 | Tater Linux | Yes | Yes |

Target metadata used by Tater and the release builds lives in
[`targets/targets.json`](targets/targets.json).

## Firmware, kernel and hardware sources

- **This repository:** Satellite applications, screen UI, installers and
  release/OTA packaging.
- [**Tater Echo Linux**](https://github.com/TaterTotterson/Tater-Echo-Linux):
  Kernel sources, boot/recovery, platform builds and baseline inputs.
- [**Tater Echo Hardware**](https://github.com/TaterTotterson/Tater-Echo-Hardware):
  Open GPU/video helpers, diagnostics, hardware interfaces and build provenance.

Vendor libraries remain device-local; they are not included in these source
repositories or public Tater firmware archives. See
[what changed in 5.0.2](https://github.com/TaterTotterson/Tater-Echo-Firmware/releases/tag/v5.0.2)
and the [release validation coverage](docs/echo-5-release-review.md).

## Features

- **GPU workspace:** Theme-aware menus, smooth transitions and redesigned home,
  camera, climate, notification and media screens on the Shows and Rook.
- **Hardware video:** Target-specific H.264 encoding/decoding and balanced
  Sat Chat profiles, with ordered camera buffers and software/JPEG fallback.
- **Conversation styles:** Smooth animated STT/reply text or Matrix-style
  cycling symbols, selectable locally or per satellite in Tater/HA Bridge.
- **Hardware microphone gain/filter:** Biscuit/Radar ADC gain and verified
  80 Hz high-pass filtering avoid redundant software processing.
- **Speak without pausing:** A matching wake-boundary model helps preserve the
  start of commands spoken immediately after the wake phrase, such as
  “Hey Tater, turn on the lights.”
- **USB Ethernet:** Automatic wired networking with Wi-Fi fallback, including a
  tested single-cable powered setup for Biscuit.
- **Sat Chat:** Satellite and phone audio/video calls; Biscuit and Radar support
  audio, while screen-equipped satellites also support video.
- **Wake engines:** On-device microWakeWord, openWakeWord, and NanoWakeWord with
  MWW + OWW and MWW + NWW dual wake-word modes, custom bundles, sensitivity,
  and room profiles.
- **Recommended wake setup:** Use **dual mode (MWW + OWW or MWW + NWW)** for
  fully on-device false-wake prevention. Both detectors must agree on the same
  wake phrase; this check needs no STT service.
- **MWW-only setups:** Enable **STT wake verification** in Tater or the Home
  Assistant bridge for false-wake prevention through your configured STT service.
- **Microphone processing:** Per-device beamforming and echo cancellation for
  each supported microphone array.
- **Voice features:** Continued conversation, playback barge-in, intercom,
  announcements, wake sounds, controls, and wake-audio training samples.
- **Live name and room:** Edit through Tater, the HA bridge, or HA's device editor
  with the updated bridge. Values are saved together in the satellite's native
  configuration, refresh the local screen, and survive restart without resetting
  Wi-Fi, pairing, or device identity.
- **Do Not Disturb:** Immediate or scheduled blocking of remote playback while
  wake detection and safety-critical timers and alarms remain active.
- **Timers and alarms:** Local alerts with spoken, physical-button, and on-screen
  Stop controls where supported.
- **Sendspin:** Synchronized multi-room and stereo PCM/FLAC playback with TTS
  overlays, audio scenes, ducking, and selectable output channels.
- **Dashboards:** Photos, weather, room sensors, music, timers, Awareness
  notifications, themes, and assistant status on screen-equipped satellites.
- **Screen workspace:** Touch menus, per-device display/night/DND/EQ settings,
  full-image notifications and large aspect-preserving video. GPU Fade, Slide
  and Off effects retain theme support; Fade is the default.
- **Touch controls:** Sat Chat, thermostats, and Room Vision camera or doorbell
  feeds with automatic fallback and optional push-to-talk.
- **LED feedback:** Biscuit and Radar animations for wake, voice, music, volume,
  mute, timers, setup, connection, and updates.
- **Bluetooth:** on-demand BLE discovery and secure GATT connections for
  services such as Meshtastic Core.
- **Setup and updates:** Captive-portal pairing and verified A/B OTA updates with
  automatic rollback.


Bluetooth stays off when unused unless continuous scanning is enabled. Choose **Scan for devices** in Tater or the HA
bridge to discover nearby peripherals; discovery times out and pauses during
voice activity. Opening Bluetooth settings does not start a scan. Active GATT
connections keep the radio enabled until disconnected, then it powers down
after a short idle delay. Saved bonds are preserved and do not start scanning.
Broadcast-only sensors need the opt-in continuous scanning mode. Bluetooth speaker audio is not provided by this proxy.

Continuous Bluetooth scanning is **off by default**. In Tater's global satellite
settings or the Home Assistant bridge's Voice Defaults, enable **Continuous
Bluetooth scanning** to receive ongoing BLE sensor broadcasts. Each capable
satellite can choose **Use global setting**, **On**, or **Off**. Scanning pauses
during voice activity. Turning it off preserves active GATT connections and
manual discovery. This does not restore Tater room presence or movement tracking;
HA integrations can consume the forwarded advertisements independently.

## USB Ethernet adapters

Tater tested USB Ethernet with the powered
[UCTRONICS B0B9ZLVGJ4](https://www.amazon.com/dp/B0B9ZLVGJ4) adapter on Biscuit,
Checkers, Cronos, Crown, Athena, and Rook.

Biscuit can receive both power and Ethernet through the adapter, giving it a
simple PoE-style setup. Checkers, Cronos, Crown, Athena, and Rook continue using
their normal power supplies. Radar support is included but currently disabled
because using it requires a permanent internal USB hardware modification.

Similar powered USB Ethernet adapters may also work, but only the adapter linked
above has been tested. See
[`docs/usb-ethernet-platforms.md`](docs/usb-ethernet-platforms.md) for technical
details and per-device test results.

## Before you install

> [!IMPORTANT]
> **v5.0.0 requires one full USB/TWRP factory installation on every supported Echo
> target, including devices already on v4.x.** Older installations cannot cross this hardware/kernel platform boundary
> through OTA. Use the factory archive matching the exact device; the installer
> preserves verified Tater pairing, Wi-Fi, SSH, and satellite settings by
> default, or pass `--factory-reset` for a clean start. After v5.0.0 is installed,
> Tater can deliver compatible application and root-system updates through its
> verified A/B OTA flow with automatic rollback.

> [!NOTE]
> On Checkers, Cronos, Crown, Athena, and Rook, hold Volume Up while the satellite
> starts to enter TWRP.
>
> **Biscuit and Radar on v5.0.0 or newer:** Hold **Volume Up before powering
> on**, then keep holding through the early three-second confirmation to enter
> TWRP. This shortcut is installed by the v5 USB factory upgrade; no
> `to_twrp.py` command is needed. Keep normal power connected throughout the
> recovery handoff.
>
> **Pre-v5 Biscuit and Radar:**
>
> 1. Leave normal power connected and boot the satellite normally into Tater.
> 2. Extract the v5 factory archive for the device.
> 3. Connect the satellite directly by USB.
> 4. Open Terminal in the extracted archive folder and run:
>
>    ```bash
>    python3 to_twrp.py
>    ```
>
>    On Windows, use `py -3 to_twrp.py`.
>
> 5. Wait for the computer to detect TWRP over USB.
> 6. Run the factory installer:
>
>    ```bash
>    ./install.sh
>    ```
>
> For this pre-v5 upgrade, you do not need to hold Volume Up or enter Tater
> Recovery. Do not use `--repair`; it only repairs an existing Tater system
> slot. Keep normal power connected throughout the recovery handoff.

> [!IMPORTANT]
> Athena's installer validates the display panel and unit-specific speaker
> tuning before writing either partition. Keep the private Fire OS backup it
> creates; it is required for rollback and contains that unit's original
> speaker tuning. See [`docs/athena.md`](docs/athena.md) for the supported
> hardware contract and regression checklist.

## Install Biscuit — Echo Dot 2

Use these instructions only for the Echo Dot 2nd Generation (`biscuit`, model
**RS03QR**).

### What you need

- The
  [amonet-biscuit v2.0.0 bootloader unlock](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-dot-2nd-gen-2016-biscuit.4761416/)
  with working TWRP.
- Python 3 and `adb` on the computer.
- The Biscuit factory archive from the
  [latest release](https://github.com/TaterTotterson/Tater-Echo-Firmware/releases/latest).

Do not flash or boot Fire OS as part of the Tater installation.

### Install or upgrade

1. Download and extract `tater-echo-biscuit-<version>-factory.tar.gz`.
2. Enter TWRP.

   **Tater v5.0.0 or newer:** Hold **Volume Up before powering on**, and keep
   holding through the early three-second confirmation to enter TWRP. Keep USB
   and normal power connected throughout the handoff.

   **Tater earlier than v5.0.0, including v4.2.3:**

   1. Leave normal power connected and boot the Biscuit normally into Tater.
   2. Connect it directly to the computer by USB.
   3. Open Terminal in the extracted factory archive folder.
   4. Run:

      ```bash
      python3 to_twrp.py
      ```

      On Windows, use `py -3 to_twrp.py`.

   5. Wait for the computer to detect TWRP over USB; the ring turns white.

   For a new installation, enter TWRP using the amonet-biscuit instructions.

3. Verify the archive before making changes:

   ```bash
   ./install.sh --verify-bundle
   ```

4. Start the installation:

   ```bash
   ./install.sh
   ```

5. Keep USB connected and keep the Biscuit powered until installation finishes.
6. A previously paired Biscuit reconnects automatically. On a new or reset
   Biscuit, join `Tater-Setup-XXXX` and complete the setup page.

Add `--factory-reset` to the install command only when you want to erase the
saved Wi-Fi, pairing, SSH, and satellite settings.

### What the installer does

- Confirms that the archive and connected satellite are both Biscuit.
- Saves private recovery backups of the boot-critical partitions.
- Installs the A/B Tater Linux system and automatic-return TWRP handoff.
- Preserves verified Tater setup by default while removing obsolete application
  slots.
- Retains the stock system partitions and a verified TWRP copy.

Keep the generated `backups/` directory private. On **v5.0.0 or newer**, hold
**Volume Up before powering on** and keep holding through the early
three-second confirmation to enter **TWRP**. Keep normal power connected
throughout the handoff. See the shared
[`factory/dot-linux` guide](factory/dot-linux/README.md) for system repair and
advanced recovery options.

> [!NOTE]
> A factory install or System OTA reboots Biscuit into a trial root-system
> slot. After the health check passes, Biscuit commits that slot in place; it
> does not perform the additional five-minute confirmation restart used by
> Checkers, Cronos, Crown, and Rook. Routine application OTA and ordinary boots do not
> trigger that root-slot confirmation behavior.

## Install Radar — Echo 2

Start with the 2017 full-size Echo 2 (`radar`, model **XC56PY**) after completing
the [amonet-radar v1.0.0 bootloader unlock](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-2nd-gen-2017-radar.4801290/)
and confirming that TWRP works. Do not flash or boot Fire OS as part of the
Tater installation. The device has no external USB socket; keep normal power
connected and use the D+, D-, and GND pads documented in that guide.
These steps are also the required upgrade path for every Radar running Tater
firmware earlier than v5.0.0, including v4.2.3.

1. Download and extract `tater-echo-radar-<version>-factory.tar.gz`.
2. Enter TWRP.

   **Tater v5.0.0 or newer:** Hold **Volume Up before powering on**, and keep
   holding through the early three-second confirmation to enter TWRP. Keep USB
   and normal power connected throughout the handoff.

   **Tater earlier than v5.0.0, including v4.2.3:**

   1. Leave normal power connected and boot the Radar normally into Tater.
   2. Connect its internal USB pads to the computer.
   3. Open Terminal in the extracted factory archive folder.
   4. Run:

      ```bash
      python3 to_twrp.py
      ```

      On Windows, use `py -3 to_twrp.py`.

   5. Wait for the computer to detect TWRP over USB.

   For a new installation, enter TWRP using the amonet-radar instructions.

3. Verify, then install the bundle:

   ```bash
   ./install.sh --verify-bundle
   ./install.sh
   ```

4. A previously paired Radar reconnects automatically. On a new/reset unit,
   join `Tater-Setup-XXXX` and complete setup.

The installer uses the pinned Radar-specific Linux kernel, builds the recovery
image from the unit's own TWRP header, verifies every partition backup and
write, and retains the stock system slots as first-boot firmware donors. Keep
the private backup and USB connection available. On **v5.0.0 or newer**, hold
**Volume Up before powering on** and keep holding through the early
three-second confirmation to enter **TWRP**. Keep normal power connected
throughout the handoff. See the shared
[`factory/dot-linux` guide](factory/dot-linux/README.md) for system repair and
advanced recovery options.

> [!NOTE]
> A factory install or System OTA reboots Radar into a trial root-system slot.
> After the health check passes, Radar commits that slot in place; it does not
> perform the additional five-minute confirmation restart used by Checkers,
> Cronos, Crown, and Rook. Routine application OTA and ordinary boots do not trigger
> that root-slot confirmation behavior.

## Install Checkers — Echo Show 5

Start with an unlocked Echo Show 5 **1st Generation** (`checkers`, model
**H23K37**), amonet-checkers 2.0.1 or newer, and working TWRP. The
[Checkers unlock guide](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-5-1st-gen-2019-checkers.4762900/)
covers those prerequisites.

Every Checkers running Tater firmware earlier than v4.0.0 must use these
USB/TWRP factory steps once. Existing setup is preserved unless
`--factory-reset` is selected.

1. Download and extract `tater-echo-checkers-<version>-factory.tar.gz` from the
   [latest release](https://github.com/TaterTotterson/Tater-Echo-Firmware/releases/latest).
2. Boot Checkers into TWRP. Connect a USB **data** cable and keep external
   power connected.
3. Verify the bundle, then run the conversion:

   ```bash
   ./install.sh --verify-bundle
   ./install.sh
   ```

4. An already paired Checkers reconnects automatically. On a new/reset unit,
   join `Tater-Setup-XXXX` and complete the setup page.

This factory conversion reformats userdata and turns the former system
partition into an A/B Tater Linux store. It preserves TWRP and recovery
backups plus verified Tater setup, downloads only the pinned and
checksum-verified LineageOS driver
source, and never boots LineageOS. Routine updates are OTA afterward. See the
[`factory/checkers-linux` guide](factory/checkers-linux/README.md) for Windows,
USB provisioning, checksum, and recovery instructions.

> [!NOTE]
> After pairing, a newly installed Checkers root-system slot must stay
> connected and healthy for five minutes. It then commits and deliberately
> restarts one additional time so the shared root/store filesystem returns
> read-only. A System OTA therefore has its activation reboot followed by this
> one confirmation restart. Ordinary boots and application-only OTA do not
> trigger the delayed root-slot restart.

## Install Cronos — Echo Show 5 (2nd Gen)

Cronos support is for the 2021 Echo Show 5 **2nd Generation** (`cronos`), model
**C76N8S**. Start with that exact model, unlocked with amonet-cronos v2.0.1 and
booted into TWRP. See the
[Cronos unlock guide](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-5-2nd-gen-2021-cronos.4772596/).

Cronos support is hardware-tested. Use only the Cronos factory archive; the
similar-looking Checkers archive is not compatible.

1. Download and extract `tater-echo-cronos-<version>-factory.tar.gz`.
2. Boot Cronos into TWRP, connect a USB data cable, and keep external power on.
3. Verify the bundle and run the installer:

   ```bash
   ./install.sh --verify-bundle
   ./install.sh
   ```

4. On a new/reset unit, join `Tater-Setup-XXXX` and complete the setup page.

The installer verifies that the attached device reports `cronos`, downloads
and verifies the pinned Cronos LineageOS 18.1 v0.4 driver baseline, installs
the Tater Linux A/B system, and preserves the dedicated TWRP recovery
partition. See [`factory/cronos-linux`](factory/cronos-linux/README.md).

> [!NOTE]
> A factory install or System OTA reboots Cronos into a trial root-system
> slot. After five connected, healthy minutes, Cronos commits the slot and
> restarts once more with read-only root/store mounts. Routine application OTA
> and ordinary boots do not trigger that confirmation restart.

## Install Crown — Echo Show 8 (1st Gen)

Crown support is hardware-tested on model **C7H6N3**, codename `crown`.
Start with that exact model, unlocked with amonet-crown v2.0.1 or newer and
able to boot TWRP. Follow the
[Crown unlock guide](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-8-1st-gen-2019-crown.4766687/).
Do not use this on the second-generation Echo Show 8 (model A8H3N2).

Every Crown running Tater firmware earlier than v4.0.0 must use these USB/TWRP
factory steps once. Existing setup is preserved unless `--factory-reset` is
selected.

1. Download and extract `tater-echo-crown-<version>-factory.tar.gz`.
2. Boot Crown into TWRP, connect a USB data cable, and keep external power on.
3. Verify the bundle and run the conversion:

   ```bash
   ./install.sh --verify-bundle
   ./install.sh
   ```

4. An already paired Crown reconnects automatically. On a new/reset unit, join
   `Tater-Setup-XXXX` and complete the setup page.

The installer requires TWRP to report `ro.product.device=crown`, preserves
recovery, backups, and verified Tater setup, and uses checksum-pinned Crown
boot and vendor-driver inputs. It reformats userdata and the former system
partition but does not restore old OTA application slots. See the
[`factory/crown-linux` guide](factory/crown-linux/README.md) for exact model,
checksum, provisioning, and recovery requirements.

> [!NOTE]
> After pairing, a newly installed Crown root-system slot must stay connected
> and healthy for five minutes. It then commits and deliberately restarts one
> additional time so the shared root/store filesystem returns read-only. A
> System OTA therefore has its activation reboot followed by this one
> confirmation restart. Ordinary boots and application-only OTA do not trigger
> the delayed root-slot restart.

## Install Athena — Echo Show 8 (2nd Gen)

Athena is the 2021 second-generation Echo Show 8, model **A8H3N2**. It is not
Crown. Begin with Fire OS 7080 / PS7574.1.7080N and complete the
[saiyaku-athena unlock and TWRP procedure](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-8-2nd-gen-2021-athena.4804958/).

Every Athena running Tater firmware earlier than v4.0.0 must use these USB/TWRP
factory steps once. Existing setup is preserved unless `--factory-reset` is
selected.

1. Download and extract `tater-echo-athena-<version>-factory.tar.gz`.
2. Boot Athena into TWRP, connect USB data, and keep normal power attached.
3. Verify the bundle and perform the write-free hardware preflight:

   ```bash
   ./install.sh --verify-bundle
   ./install.sh --dry-run
   ```

4. Read the reported panel, partition, and TAS5805M tuning results. If all are
   recognized, run `./install.sh` and keep the resulting private backup.
5. An already paired Athena reconnects automatically. On a new/reset unit,
   join `Tater-Setup-XXXX` and complete Tater pairing.

The installer uses TECHO5's pinned 64-bit mainline kernel and Athena store
layout while Tater runs as an ARMv7 userspace. It writes only `system` p21 and
`boot` p20, preserves TWRP and the unlock partitions, and injects the speaker
tuning from that unit's own Fire OS boot image. Do not use another unit's
filled boot image, and do not bypass an unknown panel with `--force-panel`
unless you are prepared to recover a dark display. Existing Tater setup is
preserved by default; `--factory-reset` starts clean. See
[`factory/athena-linux/README.md`](factory/athena-linux/README.md) and
[`docs/athena.md`](docs/athena.md).

> [!NOTE]
> A factory install or System OTA reboots Athena into a trial root-system slot.
> After the connected health check passes, Athena commits that slot in place;
> it does not perform the additional five-minute confirmation restart used by
> Checkers, Cronos, Crown, and Rook. Routine application OTA and ordinary boots do not
> trigger that root-slot confirmation behavior.

## Install Rook — Echo Spot

Start with an unlocked 2017 Echo Spot **1st Generation** (`rook`, model
**VN94DQ**), amonet-rook v2.0.0, and working TWRP.

Every Rook running Tater firmware earlier than v4.0.0 must use this USB/TWRP
factory path once. For that reinstall, add `--reinstall-existing-tater` to both
the preflight and install commands. Existing setup is preserved unless
`--factory-reset` is also selected.

1. Download and extract `tater-echo-rook-<version>-factory.tar.gz` from the
   [latest release](https://github.com/TaterTotterson/Tater-Echo-Firmware/releases/latest).
2. Boot Rook into TWRP. Connect USB while keeping normal power connected.
3. Verify the bundle and device without writing anything:

   ```bash
   ./install.sh --verify-bundle
   ./install.sh --preflight-only
   ```

   When upgrading an existing Tater installation earlier than v4.0.0, use
   `./install.sh --preflight-only --reinstall-existing-tater` instead.

4. Run `./install.sh` and type `ERASE` only after checking the displayed model
   and partition information. Keep both cables connected until first-boot
   checks finish.

   When upgrading an existing Tater installation earlier than v4.0.0, run
   `./install.sh --reinstall-existing-tater` instead.
5. An already paired Rook reconnects automatically. On a new/reset unit, join
   the `Tater-Setup-XXXX` network shown on the Spot and complete setup.

The conversion creates an A/B Tater Linux store, preserves TWRP, and saves
private recovery backups plus verified Tater setup. It uses only the pinned and checksum-verified Rook
LineageOS package as a source for hardware drivers; LineageOS is not booted.
See the [`factory/rook-linux` guide](factory/rook-linux/README.md) for complete
prerequisites, Windows commands, reinstall rules, and recovery steps.

> [!NOTE]
> After pairing, a newly installed Rook root-system slot must stay connected
> and healthy for five minutes. It then commits and deliberately restarts one
> additional time so the shared root/store filesystem returns read-only. A
> System OTA therefore has its activation reboot followed by this one
> confirmation restart. Ordinary boots and application-only OTA do not trigger
> the delayed root-slot restart.

Every factory archive contains `to_recovery.py` and the repair payload. From a
normally booted Tater Linux satellite, connect USB and run
`python3 to_recovery.py` inside the extracted archive. After the satellite
enters Tater Recovery, repair its inactive root slot with
`./install.sh --repair` (`py -3 install.py --repair` on Windows). The repair
preserves Wi-Fi, pairing, room, and satellite settings. Add `--factory-reset`
only when those settings should also be cleared.

On **Biscuit and Radar with the v5 factory boot image**, holding Volume Up
before powering on enters **TWRP** through the early boot handoff. The later
**Tater Recovery** gesture is separate: an uninterrupted five-second hold
during the first 90 seconds of Tater Linux startup arms the one-boot rescue
environment. That later gesture also remains available on older boot images.

Checkers, Cronos, Crown, Athena, and Rook still reach their retained TWRP first
in the native boot chain; a verified one-command router then arms the existing
Tater slot-store rescue marker and returns through the normal boot image. The
router checks the boot image and Tater store before writing anything. If any
check fails, it returns to TWRP instead of guessing or modifying recovery.

TWRP remains the explicit lower-level, device-specific fallback. On v5 Biscuit
and Radar, use the Volume Up power-on shortcut above. The `python3 to_twrp.py`
helper is the pre-v5 entry route and remains an advanced fallback from a
normally booted satellite; on screen devices it marks that boot so the router
deliberately stays in TWRP. A unit that cannot use these routes still has its
normal amonet/TWRP recovery procedure.

## Updates and release files

v4.0.0 itself is a one-time USB/TWRP update for every supported target. Do not
offer or install its application OTA on a pre-v4 satellite as a substitute for
the matching factory archive. This boundary installs the pinned Tater Echo
Linux platform, system updater, recovery changes, and target-specific kernel or
boot components that a pre-v4 updater cannot safely replace as one transaction.
The factory path is also the only path that applies the guarded boot-logo work.

After the v4.0.0 factory installation, use Tater's normal satellite updater for
compatible releases. Biscuit and Radar stage their daemon in A/B application
slots; Checkers, Cronos, Crown, Athena, and Rook stage the daemon and native display
together. Tater can then stage a verified rootfs in the inactive Linux slot.
Failed application or rootfs health checks roll back to their preceding working
slots. Kernel, boot, rescue, partition-layout, and bootloader-logo updates still
require the matching USB factory/recovery archive; they are intentionally not
System OTA payloads.

Checkers, Cronos, Crown, and Rook apply the monochrome Tater boot logo only through
guarded, verified USB factory steps. Athena never patches its protected
bootloader; its factory-built system store safely paints the Tater mark at the
first Linux framebuffer stage, so a brief Amazon frame can remain immediately
after power-on. Unsupported or unknown layouts retain Amazon's logo.

| Release file | Use |
|---|---|
| `tater-echo-biscuit-vX.Y.Z-factory.tar.gz` | Complete Biscuit installation or recovery |
| `tater-echo-biscuit-vX.Y.Z-ota.tar.gz` | Biscuit application OTA |
| `tater-echo-radar-vX.Y.Z-factory.tar.gz` | Complete Radar installation or recovery |
| `tater-echo-radar-vX.Y.Z-ota.tar.gz` | Radar application OTA |
| `tater-echo-checkers-vX.Y.Z-factory.tar.gz` | Complete Checkers USB conversion |
| `tater-echo-checkers-vX.Y.Z-ota.tar.gz` | Checkers application OTA |
| `tater-echo-cronos-vX.Y.Z-factory.tar.gz` | Complete Cronos USB conversion |
| `tater-echo-cronos-vX.Y.Z-ota.tar.gz` | Cronos application OTA |
| `tater-echo-crown-vX.Y.Z-factory.tar.gz` | Complete Crown USB conversion |
| `tater-echo-crown-vX.Y.Z-ota.tar.gz` | Crown application OTA |
| `tater-echo-athena-vX.Y.Z-factory.tar.gz` | Complete Athena USB conversion |
| `tater-echo-athena-vX.Y.Z-ota.tar.gz` | Athena application OTA |
| `tater-echo-rook-vX.Y.Z-factory.tar.gz` | Complete Rook USB conversion |
| `tater-echo-rook-vX.Y.Z-ota.tar.gz` | Rook application OTA |
| `tater-echo-TARGET-vX.Y.Z-system-ota.tar.gz` | Target-matched Tater Linux rootfs OTA for any of the seven satellites |
| `firmware-manifest.json` | Version, compatibility, filename, size, and SHA-256 metadata used by Tater |

An annotated `vX.Y.Z` tag builds all seven targets and publishes the shared
manifest and checksums. See [`docs/firmware-releases.md`](docs/firmware-releases.md)
for the complete release and OTA contract.

## Development

Build and test the native Linux daemon and wake runtime:

```bash
linux/dot/build_linux.sh --version v0.0.0-dev --target biscuit \
  --base-rootfs /path/to/techo5-dot-rootfs.tar.gz \
  --platform /path/to/pinned/techo5-dot
(cd device && ./test_microwakeword_runtime.sh)
(cd device && go test -race ./internal/... ./pkg/...)
```

Tagged release builds compile the appropriate daemon, native screen/camera
components, wake runtime, and complete Tater Linux rootfs in GitHub Actions.
All Tater Echo Linux revisions, downloaded platform images, package versions, and the
multi-architecture build container are controlled by
[`platforms/tater-echo-linux-lock.json`](platforms/tater-echo-linux-lock.json). Release manifests
include that lock's SHA-256, the upstream source revision, and the immutable
builder image digest. The lock also records each builder platform's immutable
manifest digest so mixed ARMv7/AMD64 jobs never have to retarget one local
multi-architecture image reference. Update the lock deliberately when adopting
a new upstream platform; ordinary firmware builds do not follow upstream
`latest` state.

Technical references:

- [`docs/tater-native-port.md`](docs/tater-native-port.md) — native protocol,
  Bluetooth, runtime layout, and OTA behavior
- [`docs/biscuit-hardware.md`](docs/biscuit-hardware.md) — measured Biscuit
  audio hardware
- [`docs/radar-hardware.md`](docs/radar-hardware.md) — live Radar partition,
  audio, privacy, and factory-build measurements
- [`factory/dot-linux/README.md`](factory/dot-linux/README.md) — Biscuit and
  Radar Linux installation and recovery contract
- [`docs/checkers.md`](docs/checkers.md) — Checkers hardware and native Linux
  integration
- [`docs/cronos.md`](docs/cronos.md) — Cronos hardware contract and validation
  checklist
- [`docs/crown.md`](docs/crown.md) — Crown hardware assumptions and first-unit
  validation checklist
- [`docs/athena.md`](docs/athena.md) — Athena mainline hardware contract and
  bring-up checklist
- [`linux/rook/README.md`](linux/rook/README.md) — Rook hardware and native
  Linux integration
- [`docs/led-ring-states.md`](docs/led-ring-states.md) — Biscuit LED behavior
- [`docs/usb-ethernet-platforms.md`](docs/usb-ethernet-platforms.md) — automatic
  Ethernet policy and per-satellite hardware qualification
- [`docs/ssh-access.md`](docs/ssh-access.md) — per-satellite maintenance access
  over Wi-Fi or Ethernet
- [`porting/README.md`](porting/README.md) — adding another Echo model

## Credits and license

This project uses HuskerMinion's
[TECHO5](https://github.com/HuskerMinion/techo5) platform work for the Echo
devices' Linux kernels and boot/rescue environment, device hardware enablement,
A/B rootfs tooling, and camera support. Retained licenses and exact
source-specific attribution are recorded in [`NOTICE.md`](NOTICE.md).

Supported Echo satellites also rely on R0rt1z2's amonet and saiyaku bootloader
unlock and recovery work for device preparation and installation, documented in the
[Amazon Echo development forum](https://xdaforums.com/f/amazon-echo.6148/).

The on-device wake verifier uses a compressed int8 adaptation of Michael Hansen
and Rhasspy's U.S. English Kaldi acoustic model. Tater supplies the speaker
adapter and phrase-specific verifier profiles.
[Upstream acoustic model](https://github.com/rhasspy/en-us_kaldi-rhasspy) ·
[Retained Rhasspy MIT license](device/internal/wakeword/microwakeword/native/room_verifier/LICENSE-Rhasspy.txt)

Tater-owned portions of Tater Echo Firmware are licensed under the
[GNU Affero General Public License v3](LICENSE), matching Tater. Third-party
components retain their original terms, recorded in [`NOTICE.md`](NOTICE.md)
and [`LICENSES`](LICENSES). This project is independent and is not affiliated
with or endorsed by Amazon.

## Trademarks

The Tater name and logo are governed by the [Tater Trademark Policy](TRADEMARKS.md).

### Shared wake recordings

Wake verification stays anchored to the original detector event, including
when asynchronous model confirmation or the event loop delays dispatch.
The optional boundary model still selects the command start independently.
One immutable recording supplies both verification and optional trainer
collection over the existing authenticated native WebSocket. Verification is
sent first; trainer chunks wait for two seconds without voice, music, alarms,
model downloads or OTA and are paced between live traffic. Wake/close-miss
collection and STT observe/enforce controls remain optional in Tater.

This uses negotiated streaming version 3 (`TWA3`) because the verification
range can sit inside a longer recording. Older controllers retain legacy
`TWV1` verification. Echo also retains its existing direct trainer upload
fallback for older controllers. Its phrase-aligned selection, selected audio
lane, command pre-roll/post-wake buffering, AEC, Sendspin and barge-in are
preserved. The retained trainer interval remains the established 38-frame
tail; verification is never replaced by the recording's final second.
