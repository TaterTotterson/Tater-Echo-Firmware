<p align="center">
  <img src="images/tater-echo-firmware-logo.png" alt="Tater Echo Firmware" width="560"/>
</p>

# Tater Echo Firmware

Turn a supported Amazon Echo into a voice satellite for the [Tater app](https://github.com/TaterTotterson/Tater)
or the [Tater Satellites integration for Home Assistant](https://github.com/TaterTotterson/Tater-Home-Assistant-Satellites).
The Echo handles wake detection, audio, and device controls locally. The
controller handles requests, pairing, settings, and updates. With the Home
Assistant integration, you can use your Assist pipeline by itself.

[Supported devices](#supported-devices) · [Install or update](#install-or-update) ·
[Pair your Echo](#pair-your-echo) · [Wake words](#wake-words) ·
[Troubleshooting](#troubleshooting)

## Supported devices

Match the **model number and generation** before downloading firmware. Use the
codename to pick the correct file from the
[latest release](https://github.com/TaterTotterson/Tater-Echo-Firmware/releases/latest).

| Device | Model number | Codename | Guide |
| --- | --- | --- | --- |
| Echo Dot, 2nd gen (2016) | RS03QR | `biscuit` | [Install](docs/install-and-recover.md#echo-dot-2-and-echo-2) |
| Echo, 2nd gen (2017) | XC56PY | `radar` | [Install](docs/install-and-recover.md#echo-dot-2-and-echo-2) |
| Echo Show 5, 1st gen (2019) | H23K37 | `checkers` | [Install](docs/install-and-recover.md#echo-show-5-and-show-8) |
| Echo Show 5, 2nd gen (2021) | C76N8S | `cronos` | [Install](docs/install-and-recover.md#echo-show-5-and-show-8) |
| Echo Show 8, 1st gen (2019) | C7H6N3 | `crown` | [Install](docs/install-and-recover.md#echo-show-5-and-show-8) |
| Echo Show 8, 2nd gen (2021) | A8H3N2 | `athena` | [Install](docs/install-and-recover.md#echo-show-8-2nd-gen-athena) |
| Echo Spot, 1st gen (2017) | VN94DQ | `rook` | [Install](docs/install-and-recover.md#echo-spot-rook) |

## Install or update

| Your Echo is running… | What to do |
| --- | --- |
| Stock Amazon firmware | Prepare the exact device with its required unlock and working TWRP, then install the matching factory archive over USB. Follow the [model-specific guide](docs/install-and-recover.md). |
| Tater firmware older than v5.0.0 | Use the matching **v5 factory archive over USB/TWRP** once. The installer preserves verified Wi-Fi, pairing, SSH, and satellite settings by default. |
| Tater firmware v5.0.0 or newer | Use the firmware update action in **Satellites** in Tater or **Firmware & Recovery** in the Home Assistant bridge for compatible over-the-air updates. |

## Pair your Echo

A previously paired Echo should reconnect automatically. For a new or reset unit:

1. On your phone or computer, join `Tater-Setup-XXXX`. If the setup page doesn't
   open, visit <http://192.168.4.1>.
2. Get a pairing code from **Voice & devices → Satellites → Add Satellite** in
   Tater or **Tater Satellites → Add satellite** in Home Assistant.
3. Enter your Wi-Fi details, the controller URL, the pairing code, and a device
   name and room. Save and wait for the Echo to appear online.
4. Try **“Hey Tater, turn on the lights.”**

## Wake words

Start with **Hey Tater**. To use another phrase, choose a catalog model or enter
the HTTP(S) URL of a Trainer `.wake-bundle.json` or legacy microWakeWord JSON. Use the
raw JSON URL for a GitHub-hosted model. Browse or request phrases at
[Tater Wake Words](https://taterwakewords.com/).

| Setting | What it does |
| --- | --- |
| **Single detector** | Choose microWakeWord (MWW), openWakeWord (OWW), or NanoWakeWord (NWW CNN or GRU) when the selected bundle provides it. Legacy microWakeWord JSON uses MWW. |
| **Dual mode** | Use MWW + OWW or MWW + NWW from the same bundle. Both detectors have to agree on the phrase. |
| **Wake boundary** | Finds the end of the wake phrase so the first word of your command is kept when you speak without pausing. |
| **On-device verifier** | Checks a detected wake locally. It helps reject sound-alikes, TV audio, and room noise. |

The built-in Hey Tater bundle includes all three detector options, the boundary,
and the verifier. For custom bundles, Echo automatically uses a compatible
boundary and verifier when present, in either single or dual mode. Older
bundles still load. A bundle without a verifier shows **Off** under
**On-device wake verification**.

If you already use the **STT wake check** in Tater or the Home Assistant bridge,
keep it enabled until your Echo shows **Enforcing** under **On-device wake
verification**. You can then turn it off to verify wakes entirely on the Echo.

## What you can do

- **Voice and audio.** Use follow-up conversation, intercom, announcements,
  timers, and Sendspin for synchronized music and stereo pairs.
- **Sat Chat and displays.** Echo and Echo Dot support audio calls. Echo Show
  and Echo Spot also support video calls, camera feeds, room controls, and
  dashboards for media, weather, sensors, and notifications.
  [Companion display guide](docs/companion-display.md).
- **Quiet hours.** Schedule or turn on Do Not Disturb to pause incoming playback
  while wake detection and timers stay available. [Do Not Disturb guide](docs/do-not-disturb.md).
- **Wired networking.** Supported devices prefer USB Ethernet when connected
  and fall back to Wi-Fi. Biscuit has a tested setup for power and data over one
  cable. [Adapters and device compatibility](docs/usb-ethernet-platforms.md).
- **Bluetooth peripherals.** Use **Scan for devices** from your controller.
  **Continuous Bluetooth scanning** is off by default and can be enabled for
  ongoing BLE sensor broadcasts. Scanning pauses during voice activity.
- **Device feedback.** Echo Dot and Echo show listening, playback, and update
  status through their LED rings. [LED ring guide](docs/led-ring-states.md).

## Troubleshooting

| What you see | What to check |
| --- | --- |
| The controller says a USB update is required | An Echo on pre-v5 firmware needs the matching v5 factory install. [Upgrade steps](docs/install-and-recover.md#choose-an-install-path). |
| The satellite restarts again several minutes after a factory install or System OTA | Checkers, Cronos, Crown, and Rook do this once after their health check. [Expected reboots](docs/firmware-releases.md#expected-root-system-reboots). |
| The verifier shows **Off** | Check whether the active wake bundle includes a verifier. |
| The Echo fails to start or connect after an update | See [Tater Recovery and TWRP](docs/install-and-recover.md#recovery). Keep any private recovery backups from your original installation. |

## Guides and releases

- [Changelog](CHANGELOG.md) and [firmware releases](https://github.com/TaterTotterson/Tater-Echo-Firmware/releases)
- [Release files and OTA](docs/firmware-releases.md)
- [Architecture and development](docs/tater-native-port.md)
- [SSH maintenance](docs/ssh-access.md)
- [Tater website](https://taterassistant.com/)

## Credits and license

This project uses HuskerMinion's [TECHO5](https://github.com/HuskerMinion/techo5)
platform work for Linux kernels, boot and recovery, hardware enablement, A/B
root filesystems, and camera support. Supported Echo satellites also rely on
R0rt1z2's amonet and saiyaku bootloader unlock and recovery work. See the
[Amazon Echo development forum](https://xdaforums.com/f/amazon-echo.6148/)
and [source and license notices](NOTICE.md).

The on-device wake verifier uses a compressed int8 adaptation of Michael Hansen
and Rhasspy's U.S. English Kaldi acoustic model. Tater supplies the speaker
adapter and phrase-specific verifier profiles.
[Upstream acoustic model](https://github.com/rhasspy/en-us_kaldi-rhasspy) ·
[Retained Rhasspy MIT license](device/internal/wakeword/microwakeword/native/room_verifier/LICENSE-Rhasspy.txt)

Tater-owned portions are licensed under the
[GNU Affero General Public License v3.0](LICENSE). Third-party components
retain the terms in [NOTICE.md](NOTICE.md) and [LICENSES](LICENSES).
The Tater name and logo are governed by the [Tater Trademark Policy](TRADEMARKS.md).
Tater Echo Firmware is an independent project.
