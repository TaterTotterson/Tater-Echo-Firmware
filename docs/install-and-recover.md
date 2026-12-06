# Install or recover a Tater Echo

First match the generation and model number in the
[supported-device table](../README.md#supported-devices). The codename in
the table must match the factory archive you download.

## Choose an install path

- **First install.** Start with the exact device unlocked and able to enter
  TWRP, the recovery environment the factory installer uses. Check the
  requirements for your model below.
- **Upgrading from a Tater release older than v5.0.0.** Install a matching
  v5 factory archive over USB/TWRP once. The v5 platform includes boot, kernel,
  and recovery changes that require the full installer. It preserves verified
  Tater Wi-Fi, pairing, SSH, and satellite settings by default.
- **Updating from v5.0.0 or newer.** Use the controller's over-the-air update
  action for compatible releases. Use your factory archive for a USB install
  or recovery. See the [release and OTA guide](firmware-releases.md).

## Prepare the files

1. Install Python 3 and the Android platform tools required by your model's
   factory guide.
2. Download the factory archive for your exact codename from the
   [latest release](https://github.com/TaterTotterson/Tater-Echo-Firmware/releases/latest).
   Factory archives follow the pattern `tater-echo-<target>-vX.Y.Z-factory.tar.gz`.
3. Extract the archive and open a terminal in its folder. Verify the extracted
   files before installing.

   ```sh
   ./install.sh --verify-bundle
   ```

   On Windows, use `py -3 install.py --verify-bundle`. Follow your model's
   guide for the corresponding Windows preflight and install commands.

Keep normal power connected while using the USB data connection. Keep the
installer's `backups/` directory private. Use `--factory-reset` only if you
intend to clear saved Wi-Fi, pairing, SSH, and satellite settings.

## Echo Dot 2 and Echo 2

| Device | Required preparation | USB connection |
| --- | --- | --- |
| **Biscuit** (Echo Dot 2, RS03QR) | amonet-biscuit v2.0.0 and working TWRP | Direct USB data cable |
| **Radar** (Echo 2, XC56PY) | amonet-radar v1.0.0 and working TWRP | Internal USB data connection described in the [Radar hardware notes](radar-hardware.md) and [factory guide](../factory/dot-linux/README.md) |

**First installation.** Enter TWRP using the recovery environment already
prepared for your device.

**From Tater v5.0.0 or newer.** Hold **Volume Up before powering on** and keep
holding through the early three-second confirmation. Keep power and USB
connected during the handoff.

**From an older Tater release.** Boot normally into Tater, connect USB, then
run `python3 to_twrp.py` from the extracted factory archive. On Windows use
`py -3 to_twrp.py`. Wait for the computer to detect TWRP.

Once in TWRP, run `./install.sh` from the verified bundle and follow its
confirmation prompt. Keep the satellite powered until it finishes. See the
[Biscuit and Radar factory guide](../factory/dot-linux/README.md) for a
write-free preflight and advanced recovery.

## Echo Show 5 and Show 8

| Device | Required preparation | Factory guide |
| --- | --- | --- |
| **Checkers** (Show 5, 1st gen, H23K37) | amonet-checkers v2.0.1 or newer with TWRP | [Checkers](../factory/checkers-linux/README.md) |
| **Cronos** (Show 5, 2nd gen, C76N8S) | amonet-cronos v2.0.1 with TWRP | [Cronos](../factory/cronos-linux/README.md) |
| **Crown** (Show 8, 1st gen, C7H6N3) | amonet-crown v2.0.1 or newer with TWRP | [Crown](../factory/crown-linux/README.md) |

Start the unlocked display in TWRP. On an existing Tater install, hold
**Volume Up** while the display starts to enter TWRP. Connect a USB data cable,
keep normal power connected, and run `./install.sh` from the verified bundle.
The factory guides cover operating-system prerequisites, Windows commands,
and backup and restore details.

## Echo Show 8 2nd gen (Athena)

Athena is model **A8H3N2**. The required first-install preparation is
saiyaku-athena with TWRP for Fire OS 7080 / PS7574.1.7080N. The factory
installer validates the panel and extracts the speaker tuning from that
specific unit's Fire OS boot backup.

1. Enter TWRP, connect USB data, and keep normal power attached.
2. Run the write-free preflight from the verified archive.

   ```sh
   ./install.sh --dry-run
   ```

3. Check the reported panel, partitions, and speaker tuning. Proceed with
   `./install.sh` only if the preflight recognizes them.
4. Keep the private Fire OS backup for recovery. It contains the original
   speaker tuning for that unit.

See the [Athena factory guide](../factory/athena-linux/README.md) and
[Athena hardware notes](athena.md).

## Echo Spot (Rook)

Rook is the 2017 1st-generation Echo Spot, model **VN94DQ**. Start with
amonet-rook v2.0.0 and working TWRP. Connect USB data and normal power.

1. On a first install, run `./install.sh --preflight-only` from the verified
   archive, then `./install.sh`.
2. To reinstall on an existing Tater Rook, including the move to v5 from an
   earlier release, add `--reinstall-existing-tater` to **both** commands.
3. Check the device and partitions shown by the installer before typing
   `ERASE`. Leave power and USB connected through the first-boot checks.

See the [Rook factory guide](../factory/rook-linux/README.md) for Windows,
multiple-device selection, and backup details.

## First boot

A previously paired Echo should reconnect automatically. For a new or reset
Echo, [pair it with your controller](../README.md#pair-your-echo).

Checkers, Cronos, Crown, and Rook intentionally restart once more after
staying connected and healthy for five minutes following a factory install
or System OTA. Allow the restart to finish.
[Expected root-system reboots](firmware-releases.md#expected-root-system-reboots).

## Recovery

Use **Tater Recovery** to repair an existing Tater root system. From a normally
booted Echo, connect its USB data cable and run these commands from the
extracted factory archive. Wait for the Echo to enter Tater Recovery before
running the repair command.

```sh
python3 to_recovery.py
./install.sh --repair
```

On Windows use `py -3 to_recovery.py` and `py -3 install.py --repair`.
Repair installs into the inactive root slot and preserves setup by default.
Use the **full factory install** for the pre-v5 to v5 upgrade.

For lower-level recovery, start in **TWRP**. The v5 Biscuit and Radar boot
images use the early Volume Up power-on shortcut above. The later
five-second Volume Up hold during the first 90 seconds of Tater Linux startup
enters **Tater Recovery** on those two models. Show and Spot models use
Volume Up at power-on for TWRP. The `to_twrp.py` helper is also available
from a normally booted satellite.

If the normal recovery route is unavailable, use the device-specific factory
guide above and keep your original backups. The controller's compatible OTA
updates verify the target and can roll back a failed trial boot.
[Release files and OTA](firmware-releases.md).
