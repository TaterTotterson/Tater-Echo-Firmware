"""Exercise the actual log supervisor with child processes and temporary files."""
from pathlib import Path
import os
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unittest

ROOT = Path(__file__).resolve().parents[2]


@unittest.skipUnless(shutil.which('cc'), 'a C compiler is required')
class LogBufferTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.build = tempfile.TemporaryDirectory()
        cls.binary = Path(cls.build.name) / 'tater-log'
        subprocess.run(['cc', '-std=c99', '-O2', '-Wall', '-Wextra', '-Werror',
                        str(ROOT / 'linux/common/tater-log.c'), '-o', str(cls.binary)], check=True)

    @classmethod
    def tearDownClass(cls):
        cls.build.cleanup()

    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)
        self.path = self.root / 'device.log'
        self.ready = self.root / 'ready'

    def start(self, code, interval='300000'):
        environment = {**os.environ, 'TATER_LOG_FLUSH_MS': interval}
        process = subprocess.Popen(
            [str(self.binary), str(self.path), sys.executable, '-u', '-c', code],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
            cwd=self.root, env=environment,
        )
        def cleanup():
            if process.poll() is None:
                process.terminate()
            try:
                process.communicate(timeout=3)
            except subprocess.TimeoutExpired:
                process.kill()
                process.communicate()
        self.addCleanup(cleanup)
        return process

    def wait_for(self, predicate):
        deadline = time.monotonic() + 4
        while not predicate():
            if time.monotonic() >= deadline:
                self.fail('timed out waiting for the log supervisor')
            time.sleep(.01)

    def finish(self, process):
        process.stdin.close()
        process.stdin = None
        return process.communicate(timeout=4)

    def test_routine_output_waits_in_ram_and_warning_flushes_context(self):
        process = self.start("""
from pathlib import Path
import sys
print('routine startup')
print('errors=0 last_error=none warning_count=0')
Path('ready').touch()
for line in sys.stdin:
    print(line.rstrip())
""")
        self.wait_for(self.ready.exists)
        time.sleep(.1)
        self.assertFalse(self.path.exists(), 'routine output should not touch persistent storage')
        process.stdin.write(b'WARNING: microphone unavailable\n')
        process.stdin.flush()
        self.wait_for(lambda: self.path.exists() and 'microphone unavailable' in self.path.read_text())
        text = self.path.read_text()
        self.assertIn('routine startup', text)
        self.assertIn('errors=0', text)
        self.assertEqual(self.path.stat().st_mode & 0o777, 0o600)
        self.finish(process)
        self.assertEqual(process.returncode, 0)

    def test_interval_flushes_even_when_child_is_quiet(self):
        process = self.start("""
from pathlib import Path
import sys
print('one quiet diagnostic')
Path('ready').touch()
sys.stdin.read()
""", interval='100')
        self.wait_for(self.ready.exists)
        self.wait_for(lambda: self.path.exists() and 'quiet diagnostic' in self.path.read_text())
        self.assertIsNone(process.poll())
        self.finish(process)

    def test_error_split_across_reads_flushes_without_waiting_for_interval(self):
        process = self.start("""
from pathlib import Path
import sys, time
sys.stderr.write('ER')
sys.stderr.flush()
time.sleep(.05)
print('ROR: camera failed', file=sys.stderr)
Path('ready').touch()
sys.stdin.read()
""")
        self.wait_for(self.ready.exists)
        self.wait_for(lambda: self.path.exists() and 'ERROR: camera failed' in self.path.read_text())
        self.finish(process)

    def test_crash_status_is_preserved_and_large_output_is_rotated(self):
        process = self.start("""
import sys
sys.stdout.buffer.write(b'x' * (4 * 1024 * 1024) + b'\\nlast diagnostic\\n')
sys.exit(37)
""")
        process.communicate(timeout=5)
        self.assertEqual(process.returncode, 37, 'rollback logic needs the original exit status')
        self.assertIn('last diagnostic', self.path.read_text())
        archive = self.path.with_name('device.log.1')
        self.assertTrue(archive.exists())
        for path in (self.path, archive):
            self.assertLessEqual(path.stat().st_size, 1024 * 1024)
        self.assertEqual({path.name for path in self.root.iterdir()}, {'device.log', 'device.log.1'})

    def test_common_failure_without_severity_prefix_is_saved_promptly(self):
        process = self.start("""
from pathlib import Path
import sys
print('[setup] save preferences: permission denied')
Path('ready').touch()
sys.stdin.read()
""")
        self.wait_for(self.ready.exists)
        self.wait_for(lambda: self.path.exists() and 'permission denied' in self.path.read_text())
        self.finish(process)

    def test_shutdown_signal_reaches_child_and_flushes_final_output(self):
        process = self.start("""
from pathlib import Path
import signal, sys

def shutdown(_signal, _frame):
    print('final shutdown diagnostic')
    sys.exit(42)
signal.signal(signal.SIGTERM, shutdown)
print('startup context')
Path('ready').touch()
signal.pause()
""")
        self.wait_for(self.ready.exists)
        process.send_signal(signal.SIGTERM)
        process.communicate(timeout=4)
        self.assertEqual(process.returncode, 42)
        self.assertIn('startup context', self.path.read_text())
        self.assertIn('final shutdown diagnostic', self.path.read_text())

    def test_storage_failure_keeps_draining_child_and_retains_bounded_tail(self):
        self.path = self.root / 'missing' / 'device.log'
        process = self.start("""
from pathlib import Path
import sys
sys.stdout.buffer.write(b'x' * (2 * 1024 * 1024))
sys.stdout.flush()
Path('ready').touch()
sys.stdin.read()
print('\\nlast diagnostic')
sys.exit(37)
""")
        self.wait_for(self.ready.exists)
        self.path.parent.mkdir()
        _, error = self.finish(process)
        self.assertEqual(process.returncode, 37)
        self.assertIn(b'cannot save', error)
        text = self.path.read_text()
        self.assertIn('discarded', text)
        self.assertIn('last diagnostic', text)
        self.assertLessEqual(self.path.stat().st_size, 128 * 1024 + 128)

    def test_missing_program_returns_failure_with_its_diagnostic(self):
        result = subprocess.run([str(self.binary), str(self.path), '/missing/tater-device'], capture_output=True, timeout=4)
        self.assertEqual(result.returncode, 127)
        self.assertIn('exec failed', self.path.read_text())

    def test_descendants_cannot_hold_the_supervisor_open_after_child_exit(self):
        process = self.start("""
import subprocess, sys
subprocess.Popen([sys.executable, '-c', 'import time; time.sleep(30)'])
print('child exited, descendant still owns stdout')
sys.exit(37)
""")
        process.communicate(timeout=4)
        self.assertEqual(process.returncode, 37)
        self.assertIn('child exited', self.path.read_text())

    @unittest.skipUnless(sys.platform == 'linux', 'Linux parent-death guarantee')
    def test_killed_collector_does_not_leave_a_microphone_owner_running(self):
        process = self.start("""
from pathlib import Path
import os, time
Path('child.pid').write_text(str(os.getpid()))
Path('ready').touch()
time.sleep(30)
""")
        self.wait_for(self.ready.exists)
        child = int((self.root / 'child.pid').read_text())
        process.kill()
        process.communicate(timeout=4)
        def stopped():
            try:
                state = Path(f'/proc/{child}/stat').read_text().split(') ', 1)[1].split()[0]
                return state == 'Z'
            except FileNotFoundError:
                return True
        self.wait_for(stopped)


if __name__ == '__main__':
    unittest.main()
