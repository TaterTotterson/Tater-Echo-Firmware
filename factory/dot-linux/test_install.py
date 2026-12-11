from __future__ import annotations

import importlib.util
from pathlib import Path
import tempfile
import unittest
from unittest import mock


INSTALL_PATH = Path(__file__).with_name("install.py")
SPEC = importlib.util.spec_from_file_location("dot_linux_install", INSTALL_PATH)
assert SPEC is not None and SPEC.loader is not None
install = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(install)


class FakeAdb:
    def __init__(self, data_ready: bool = True, cache_ready: bool = False,
                 format_ready: bool = True) -> None:
        self.data_ready = data_ready
        self.cache_ready = cache_ready
        self.format_ready = format_ready
        self.commands: list[str] = []

    def sh(self, command: str) -> str:
        self.commands.append(command)
        if "mke2fs" in command:
            return "TATER_CACHE_READY" if self.format_ready else "mke2fs failed"
        if "TATER_DATA_READY" in command:
            return "TATER_DATA_READY" if self.data_ready else ""
        if "TATER_CACHE_READY" in command:
            return "TATER_CACHE_READY" if self.cache_ready else ""
        return ""


class DotLinuxStorageTests(unittest.TestCase):
    def test_blank_cache_is_deferred_without_formatting(self) -> None:
        adb = FakeAdb(cache_ready=False)

        ready = install.mount_install_storage(adb, "/dev/userdata", "/dev/cache")

        self.assertFalse(ready)
        self.assertFalse(any("mke2fs" in command for command in adb.commands))

    def test_existing_cache_is_reused(self) -> None:
        adb = FakeAdb(cache_ready=True)

        self.assertTrue(install.mount_install_storage(adb, "/dev/userdata", "/dev/cache"))
        self.assertFalse(any("mke2fs" in command for command in adb.commands))

    def test_userdata_must_be_mountable(self) -> None:
        with self.assertRaisesRegex(install.Fail, "could not mount userdata"):
            install.mount_install_storage(
                FakeAdb(data_ready=False), "/dev/userdata", "/dev/cache"
            )

    def test_cache_initialization_requires_verified_mount(self) -> None:
        adb = FakeAdb(format_ready=True)

        install.initialize_cache(adb, "/dev/cache")

        command = next(command for command in adb.commands if "mke2fs" in command)
        self.assertIn("mke2fs -F -t ext4 -L cache /dev/cache", command)
        self.assertIn("grep -q ' /cache ' /proc/mounts", command)

    def test_cache_initialization_failure_is_fatal(self) -> None:
        with self.assertRaisesRegex(install.Fail, "could not initialize"):
            install.initialize_cache(FakeAdb(format_ready=False), "/dev/cache")


class DotLinuxRootfsTests(unittest.TestCase):
    def test_windows_host_sends_linux_line_endings_to_twrp(self) -> None:
        original_open = Path.open

        def windows_open(path, *args, **kwargs):
            mode = kwargs.get("mode", args[0] if args else "r")
            if "b" not in mode and kwargs.get("newline") is None:
                kwargs["newline"] = "\r\n"
            return original_open(path, *args, **kwargs)

        with tempfile.TemporaryDirectory() as temporary:
            work = Path(temporary)
            rootfs = work / "rootfs.tar.gz"
            rootfs.write_bytes(b"rootfs fixture")
            sent = {}

            def push(adb, source, remote):
                sent[remote] = source.read_bytes()

            adb = mock.Mock()
            adb.sh.return_value = "slot a: test rootfs"
            with mock.patch.object(Path, "open", windows_open), \
                    mock.patch.object(install, "push_checked", side_effect=push):
                install.install_rootfs(adb, rootfs, work, "/tmp/tater-linux")

            script = sent["/tmp/tater-linux/slot.sh"]
            self.assertTrue(script.startswith(b"set -e\n"))
            self.assertNotIn(b"\r", script)

    def test_rootfs_failure_is_reported(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            adb = mock.Mock()
            adb.sh.return_value = "unpacked slot has no /sbin/init"
            with mock.patch.object(install, "push_checked"), \
                    self.assertRaisesRegex(install.Fail, "unpacked slot has no /sbin/init"):
                install.install_rootfs(adb, Path("rootfs.tar.gz"), Path(temporary), "/tmp/tater-linux")


if __name__ == "__main__":
    unittest.main()
