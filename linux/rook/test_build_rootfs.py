import importlib.util
import hashlib
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch


MODULE = Path(__file__).with_name("build_rootfs.py")
SPEC = importlib.util.spec_from_file_location("rook_build_rootfs", MODULE)
build_rootfs = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(build_rootfs)


class RookRootfsTests(unittest.TestCase):
    def test_rootfs_bundles_only_the_retired_redirect_cleanup_helper(self):
        source = MODULE.read_text()
        self.assertIn('root / "usr/local/sbin/tater-recovery-router"', source)
        self.assertNotIn('root / "usr/share/tater/recovery/twrp-router.sh"', source)
        self.assertIn("Volume Up enters TWRP", source)

    def test_factory_wifi_mac_is_set_before_link_up(self):
        source = """#!/bin/sh
t5_ipv6_private() { :; }
# t5_wifi_up <module.ko> <wpa.conf>: test fixture
t5_wifi_up() {
\tt5_ipv6_private wlan0
\tn=0; until ip link set wlan0 up 2>/tmp/ifup.err; do
\t\tsleep 1
\tdone
}
"""
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            library = root / "lib/techo5-lib.sh"
            library.parent.mkdir(parents=True)
            library.write_text(source)
            build_rootfs.common.patch_rook_wifi_mac(root)
            patched = library.read_text()
            subprocess.run(["sh", "-n", str(library)], check=True)

        self.assertIn('case "$(cat "/sys/class/net/$iface/address"', patched)
        self.assertIn("00:90:4c:*", patched)
        self.assertIn("/proc/idme/mac_addr", patched)
        self.assertIn("/proc/idme/serial", patched)
        self.assertIn("mac=02$digest", patched)
        self.assertIn("?[13579bdf]*", patched)
        self.assertLess(
            patched.index("until tater_rook_wifi_mac wlan0"),
            patched.index("until ip link set wlan0 up"),
        )

    def test_current_pinned_wifi_helper_keeps_order_and_rook_fallback(self):
        source = """#!/bin/sh
t5_wifi_mac() { :; }
# t5_wifi_up <module.ko> <wpa.conf>: current pinned fixture
t5_wifi_up() {
\tt5_ipv6_private wlan0
\tn=0; until t5_wifi_mac wlan0; do
\t\tsleep 1
\tdone
\tn=0; until ip link set wlan0 up 2>/tmp/ifup.err; do
\t\tsleep 1
\tdone
}
"""
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            library = root / "lib/techo5-lib.sh"
            library.parent.mkdir(parents=True)
            library.write_text(source)
            build_rootfs.common.patch_rook_wifi_mac(root)
            patched = library.read_text()
            subprocess.run(["sh", "-n", str(library)], check=True)

        self.assertEqual(1, patched.count("tater_rook_wifi_mac()"))
        self.assertEqual(1, patched.count("until tater_rook_wifi_mac wlan0"))
        self.assertNotIn("until t5_wifi_mac wlan0", patched)
        self.assertIn("/proc/idme/serial", patched)
        self.assertLess(
            patched.index("until tater_rook_wifi_mac wlan0"),
            patched.index("until ip link set wlan0 up"),
        )

    def test_rejects_current_wifi_helper_when_mac_runs_after_link_up(self):
        source = """#!/bin/sh
t5_wifi_mac() { :; }
# t5_wifi_up <module.ko> <wpa.conf>: invalid pinned fixture
t5_wifi_up() {
\tn=0; until ip link set wlan0 up 2>/tmp/ifup.err; do :; done
\tn=0; until t5_wifi_mac wlan0; do :; done
}
"""
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            library = root / "lib/techo5-lib.sh"
            library.parent.mkdir(parents=True)
            library.write_text(source)
            with self.assertRaisesRegex(SystemExit, "after link-up"):
                build_rootfs.common.patch_rook_wifi_mac(root)

    def test_wifi_mac_guard_uses_factory_then_serial_fallback(self):
        source = """#!/bin/sh
# t5_wifi_up <module.ko> <wpa.conf>: test fixture
t5_wifi_up() {
\tt5_ipv6_private wlan0
\tn=0; until ip link set wlan0 up 2>/tmp/ifup.err; do :; done
}
"""
        cases = (
            ("00:90:4c:1a:09:00", "001122334455", "TEST-ROOK-000001", "00:11:22:33:44:55"),
            ("00:90:4c:1a:09:00", "00904C1A0900", "TEST-ROOK-000001", None),
            ("00:90:4c:1a:09:00", "00904C1A0900", "TESTROOK000001", None),
            ("02:12:34:56:78:9a", "001122334455", "TEST-ROOK-000001", "unchanged"),
        )
        for current, factory, serial, expected in cases:
            with self.subTest(current=current, factory=factory, serial=serial):
                with tempfile.TemporaryDirectory() as directory:
                    root = Path(directory)
                    library = root / "lib/techo5-lib.sh"
                    library.parent.mkdir(parents=True)
                    library.write_text(source)
                    build_rootfs.common.patch_rook_wifi_mac(root)

                    sys_net = root / "sys/class/net"
                    (sys_net / "wlan0").mkdir(parents=True)
                    (sys_net / "wlan0/address").write_text(current + "\n")
                    idme = root / "proc/idme"
                    idme.mkdir(parents=True)
                    (idme / "mac_addr").write_text(factory + "\n")
                    (idme / "serial").write_text(serial + "\n")
                    library.write_text(
                        library.read_text()
                        .replace("/sys/class/net", str(sys_net))
                        .replace("/proc/idme", str(idme))
                    )
                    ip_log = root / "ip.log"
                    harness = root / "run.sh"
                    harness.write_text("""#!/bin/sh
log() { :; }
pidof() { return 1; }
ip() { printf '%s\\n' "$*" >> "$TATER_TEST_IP_LOG"; }
. "$TATER_TEST_LIBRARY"
tater_rook_wifi_mac wlan0
""")
                    environment = os.environ.copy()
                    environment.update({
                        "TATER_TEST_IP_LOG": str(ip_log),
                        "TATER_TEST_LIBRARY": str(library),
                    })
                    result = subprocess.run(
                        ["sh", str(harness)], capture_output=True, text=True, env=environment,
                    )
                    self.assertEqual(0, result.returncode, result.stderr)
                    commands = ip_log.read_text() if ip_log.exists() else ""
                    if expected == "unchanged":
                        self.assertEqual("", commands)
                    else:
                        if expected is None:
                            # Match the firmware's ASCII-alphanumeric IDME
                            # normalization before hashing synthetic serials.
                            normalized_serial = "".join(
                                character for character in serial
                                if character.isascii() and character.isalnum()
                            )
                            digest = hashlib.sha256(normalized_serial.encode("ascii")).hexdigest()[:10]
                            raw = "02" + digest
                            expected = ":".join(raw[i:i + 2] for i in range(0, 12, 2))
                        self.assertIn(f"link set wlan0 address {expected}", commands)

    def test_both_linux_targets_build_and_package_native_onnx_runtime(self):
        repo = Path(__file__).resolve().parents[2]
        for target in ("checkers", "rook"):
            script = (repo / "linux" / target / "build_linux.sh").read_text()
            with self.subTest(target=target):
                self.assertIn("prepare_onnxruntime_linux_armv7.sh", script)
                self.assertIn("-tags server,onnxruntime", script)
                self.assertIn("ReleaseORTRuntimeSHA256=$ort_sha", script)
                self.assertIn("--onnx-runtime", script)
                self.assertIn("--hey-tater-oww-onnx", script)
                self.assertIn("TestLinuxARMv7ORTModels", script)

    def test_release_workflow_fetches_pinned_wake_models_before_build(self):
        workflow = (
            Path(__file__).resolve().parents[2] / ".github/workflows/release.yml"
        ).read_text()
        rook_job = workflow.split("\n  rook:\n", 1)[1].split("\n  publish:\n", 1)[0]

        fetch_at = rook_job.index("- name: Fetch pinned wake models")
        build_at = rook_job.index("- name: Build Rook boot and root filesystem")
        self.assertLess(fetch_at, build_at)
        self.assertIn(
            "device/build/microwakeword-testdata/hey_tater.tflite",
            rook_job,
        )
        self.assertIn(
            "device/build/microwakeword-testdata/stop.tflite",
            rook_job,
        )
        self.assertIn(
            "d3bf0d87c5c00ccfeda3cebba528c5d4012a5aaae51e61b7b01ae5af9008b4b9",
            rook_job,
        )
        self.assertIn(
            "020ef80d522cb09169a866f3aeeb58f2ad4045461937e78e8c806df29ff61eea",
            rook_job,
        )
        self.assertEqual(
            2,
            rook_job.count("--spot-source /tmp/tater-echo-linux-spot/platforms/spot"),
        )
        self.assertEqual(
            2,
            rook_job.count("--show-source /tmp/tater-echo-linux-show/platforms/show"),
        )

    def test_workflows_build_and_cache_onnx_runtime_once(self):
        repo = Path(__file__).resolve().parents[2]
        release = (repo / ".github/workflows/release.yml").read_text()
        promote = (repo / ".github/workflows/promote-onnxruntime-cache.yml").read_text()
        cache_key = (
            "tater-onnxruntime-linux-armv7-v1-${{ hashFiles("
            "'device/prepare_onnxruntime_linux_armv7.sh', "
            "'device/onnxruntime/**') }}"
        )

        shared_job = release.split("\n  onnxruntime-armv7:\n", 1)[1].split(
            "\n  ffmpeg-armv7:\n", 1
        )[0]
        self.assertIn("actions/cache@55cc8345863c7cc4c66a329aec7e433d2d1c52a9", shared_job)
        self.assertIn(cache_key, shared_job)
        self.assertEqual(
            shared_job.count("device/prepare_onnxruntime_linux_armv7.sh"),
            2,
        )
        self.assertIn("name: tater-onnxruntime-linux-armv7", shared_job)
        self.assertIn(
            "test -s device/build/onnxruntime-linux-armv7/.required-operators-sha256",
            shared_job,
        )
        self.assertIn("include-hidden-files: true", shared_job)

        decoder_job = release.split("\n  ffmpeg-armv7:\n", 1)[1].split(
            "\n  biscuit:\n", 1
        )[0]
        self.assertIn("tools/fetch_platform_input.py", decoder_job)
        self.assertIn("platforms.athena.video_decoder device/build/tater-ffmpeg", decoder_job)
        self.assertIn("platforms.athena.video_decoder.license", decoder_job)
        self.assertIn("--enable-protocol=.*srtp", decoder_job)
        self.assertIn("name: tater-ffmpeg-linux-armv7", decoder_job)

        for target, following in (
            ("checkers", "athena"), ("athena", "rook"), ("rook", "publish"),
        ):
            job = release.split(f"\n  {target}:\n", 1)[1].split(
                f"\n  {following}:\n", 1
            )[0]
            with self.subTest(target=target):
                self.assertIn("needs: [onnxruntime-armv7, ffmpeg-armv7, ota-compatibility]", job)
                self.assertIn(
                    "actions/download-artifact@9000827ccba6bdab643e8b6fd33ac0654aef8333",
                    job,
                )
                self.assertIn("name: tater-onnxruntime-linux-armv7", job)
                self.assertIn("name: tater-ffmpeg-linux-armv7", job)

        promote_job = promote.split("\n  promote:\n", 1)[1]
        self.assertIn("github.event.workflow_run.conclusion == 'success'", promote_job)
        self.assertIn(
            "actions/download-artifact@9000827ccba6bdab643e8b6fd33ac0654aef8333",
            promote_job,
        )
        self.assertIn("name: tater-onnxruntime-linux-armv7", promote_job)
        self.assertIn(
            "test -s device/build/onnxruntime-linux-armv7/.required-operators-sha256",
            promote_job,
        )
        self.assertIn("actions/cache@55cc8345863c7cc4c66a329aec7e433d2d1c52a9", promote_job)
        self.assertIn(cache_key, promote_job)

    def test_setup_ap_uses_primary_interface_without_changing_checkers_default(self):
        rook_script = Path(__file__).with_name("setup-ap.sh")
        shared_script = Path(__file__).resolve().parents[1] / "checkers/setup-ap.sh"
        subprocess.run(["sh", "-n", str(rook_script), str(shared_script)], check=True)
        rook = rook_script.read_text()
        shared = shared_script.read_text()
        self.assertIn("iw dev wlan0 set type __ap", rook)
        self.assertIn("TATER_SETUP_AP_IFACE=wlan0", rook)
        self.assertIn("TATER_SETUP_DHCP_BROADCAST=1", rook)
        self.assertNotIn("interface add ap0", rook)
        self.assertIn("AP_IFACE=${TATER_SETUP_AP_IFACE:-ap0}", shared)
        self.assertIn('ip addr add 192.168.4.1/24 dev "$AP_IFACE"', shared)
        self.assertIn('set -- --dhcp-broadcast', shared)
        self.assertIn('--interface="$AP_IFACE"', shared)

    def test_boot_keeps_uart_bluetooth_and_requires_camera(self):
        source = """#!/bin/sh
LOGDIR=/data/techo5-linux
mdev -s
t5_wifi_conf $LOGDIR/wpa_supplicant.conf
t5_bt_up "$BT_MODULE" /var/log
			reboot
			true
			reboot
		pid=$(pidof techo5 | cut -d' ' -f1)
		if [ -n "$pid" ]; then
			started=healthy
			if [ -n "$started" ]; then
				log "slot $s: daemon up for $TRIAL_SETTLE s, committing"
				slotctl commit >> /run/boot.log 2>&1
				exit 0
			fi
		fi
		if [ $now -ge $TRIAL_TIMEOUT ]; then
			log "trial timeout"
		fi
cp /run/boot.log $LOGDIR/boot.log 2>/dev/null
log "boot script done"
"""
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            boot = root / "etc/techo5/boot.sh"
            boot.parent.mkdir(parents=True)
            boot.write_text(source)
            build_rootfs.common.patch_boot(root, target="rook")
            patched = boot.read_text()

        self.assertIn('t5_bt_up "$BT_MODULE" /var/log', patched)
        self.assertIn("[ -s /run/tater-connected ]", patched)
        self.assertIn("pidof tater-show", patched)
        self.assertIn("pidof tater-camera", patched)
        self.assertNotIn("/dev/stpbt", patched)
        self.assertIn("tater-app commit", patched)

    def test_rejects_an_unpinned_base_before_extraction(self):
        with tempfile.TemporaryDirectory() as directory:
            candidate = Path(directory) / "wrong.tar.gz"
            candidate.write_bytes(b"not the signed Spot release")
            class Args:
                base_rootfs = candidate
            with self.assertRaises(SystemExit):
                build_rootfs.build(Args())

    def test_rootfs_bundles_camera_helper_and_service(self):
        from tools.test_hardware_bundle import HardwareBundleTests
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            hardware = root / "hardware"
            hardware_lock = HardwareBundleTests().fixture(hardware, "rook")
            base_tree = root / "base"
            board = base_tree / "etc/techo5/device.conf"
            board.parent.mkdir(parents=True)
            board.write_text("\n".join((
                "DATA_DEV=/dev/mmcblk0p13",
                "STORE_DEV=/dev/mmcblk0p11",
                "WIFI_MODULE=/vendor/lib/modules/amzn-bcmdhd.ko",
                "BT_UART=/dev/ttyMT1",
            )))
            base = root / "base.tar.gz"
            with tarfile.open(base, "w:gz") as archive:
                archive.add(base_tree, arcname=".")
            payload = root / "payload"
            payload.write_bytes(b"trial-binary")
            license_file = root / "LICENSE"
            license_file.write_text("MIT license\n")
            output = root / "rook.tar.gz"
            args = SimpleNamespace(
                base_rootfs=base, server=payload, show=payload, reboot=payload, log_helper=payload,
                camera=payload, ffmpeg=payload, mww_runtime=payload, onnx_runtime=payload, hey_tater_model=payload,
                hey_tater_manifest=payload, hey_tater_oww_onnx=payload,
                hey_tater_oww_metadata=payload, hey_tater_nww_cnn=payload,
                hey_tater_nww_gru=payload, hey_tater_bundle=payload, stop_model=payload,
                stop_manifest=payload, oww_melspectrogram_onnx=payload,
                oww_embedding_onnx=payload, tinyalsa=payload,
                techo5_lib=payload,
                techo5_spot_license=license_file, techo5_license=license_file,
                ffmpeg_license=license_file,
                apk_cache=root, version="v0.0.1", output=output, hardware_bundle=hardware,
            )
            with (
                patch.object(build_rootfs.hardware_bundle, "load_lock", return_value=hardware_lock),
                patch.object(build_rootfs.common, "sha256", return_value=build_rootfs.BASE_SHA256),
                patch.object(build_rootfs.common, "SETUP_PACKAGES", []),
                patch.object(build_rootfs.common, "patch_rook_wifi_mac") as wifi_patch,
                patch.object(build_rootfs.common, "patch_boot"),
                patch.object(build_rootfs.common, "patch_slotctl"),
            ):
                build_rootfs.build(args)
            wifi_patch.assert_called_once()
            with tarfile.open(output, "r:gz") as archive:
                log_helper = archive.extractfile("./usr/local/sbin/tater-log").read()
                camera = archive.extractfile("./usr/local/bin/tater-camera").read()
                ffmpeg = archive.extractfile("./usr/local/bin/tater-ffmpeg").read()
                inittab = archive.extractfile("./etc/inittab").read().decode()
                ethernet = archive.extractfile("./usr/local/sbin/tater-usb-ethernet").read().decode()
                sshd = archive.extractfile("./usr/local/sbin/tater-sshd").read().decode()
                authorize = archive.extractfile("./usr/local/sbin/tater-ssh-authorize").read().decode()
                groups = archive.extractfile("./etc/group").read().decode()
                passwd = archive.extractfile("./etc/passwd").read().decode()
                runner = archive.extractfile("./usr/local/sbin/tater-camera-run").read().decode()
                native_runners = [archive.extractfile("./usr/local/sbin/" + name).read().decode()
                                  for name in ("tater-run", "tater-show-run", "tater-camera-run")]
                license_text = archive.extractfile("./usr/share/licenses/tater-linux/TECHO5-LICENSE").read().decode()
                ffmpeg_license = archive.extractfile("./usr/share/licenses/tater-linux/FFMPEG-LGPL-2.1.txt").read().decode()
                wake_bundle = archive.extractfile("./usr/share/tater/microwakeword/hey_tater.wake-bundle.json").read()
                onnx_runtime = archive.extractfile("./usr/share/tater/microwakeword/libonnxruntime.so").read()
                onnx_classifier = archive.extractfile("./usr/share/tater/microwakeword/hey_tater.oww.onnx").read()
                techo5_lib = archive.extractfile("./lib/techo5-lib.sh").read()
            self.assertEqual(log_helper, b"trial-binary")
            self.assertEqual(camera, b"trial-binary")
            self.assertEqual(ffmpeg, b"trial-binary")
            self.assertEqual(techo5_lib, b"trial-binary")
            self.assertIn("::respawn:/usr/local/sbin/tater-camera-run", inittab)
            self.assertIn("::respawn:/usr/local/sbin/tater-usb-ethernet", inittab)
            self.assertIn("::respawn:/usr/local/sbin/tater-sshd", inittab)
            self.assertIn("automatic USB Ethernet supervisor", ethernet)
            self.assertIn("-F -E -j -k", sshd)
            self.assertIn("/proc/self/mountinfo", sshd)
            self.assertIn('mount -o bind "$SHADOW_SOURCE" "$SHADOW_TARGET"', sshd)
            self.assertIn("TATER_SSH_FAIL_SECONDS", sshd)
            self.assertNotIn("chpasswd", sshd)
            self.assertIn("OpenSSH public key", authorize)
            self.assertIn("tater-ssh:x:900:root", groups)
            self.assertIn("techo5-video:x:89:", groups)
            self.assertIn("inet:x:3003:techo5-video", groups)
            self.assertIn("techo5-video:x:89:89:", passwd)
            self.assertIn("/usr/local/bin/tater-camera", runner)
            for native_runner in native_runners:
                self.assertIn("export TATER_FIRMWARE_TARGET=rook\n", native_runner)
            policy = runner.split("LOG=", 1)[0]
            for inherited in ({}, {"TATER_FIRMWARE_TARGET": "crown"}):
                actual = subprocess.check_output(
                    ["sh", "-c", policy + 'printf "%s:%s:%s" "$TATER_FIRMWARE_TARGET" "$TATER_VENC_ENABLE" "${TATER_CHECKERS_LINEAGE_ENABLE:-0}"'],
                    env=inherited, text=True,
                )
                self.assertEqual("rook:1:0", actual,
                                 "factory Rook camera lost its own target/hardware opt-in")
            self.assertEqual(license_text, "MIT license\n")
            self.assertEqual(ffmpeg_license, "MIT license\n")
            self.assertEqual(wake_bundle, b"trial-binary")
            self.assertEqual(onnx_runtime, b"trial-binary")
            self.assertEqual(onnx_classifier, b"trial-binary")


if __name__ == "__main__":
    unittest.main()
