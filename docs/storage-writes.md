# Storage writes

Tater keeps trainer captures in memory, uses RAM-backed temporary/system-log
paths, and saves learned AEC state at most once daily. Application diagnostics
use a separate bounded collector so routine output does not append to eMMC one
message at a time.

## Application logs

The factory/system rootfs installs `/usr/local/sbin/tater-log`. The Echo daemon,
Show/Rook renderer, setup mode, and camera helper run through it with their
existing `/data/tater-linux/*.log` filenames.

- Routine stdout and stderr are buffered in RAM for up to five minutes.
- Each collector holds at most 128 KiB of pending output. A full buffer is
  saved early, so high-volume output cannot grow the RAM buffer without limit.
- Messages containing a standalone `warn`, `warning`, `error`, `failed`,
  `failure`, `fatal`, or `panic` word flush the pending context promptly.
  Common failure words such as `unavailable`, `denied`, and `timeout` are urgent
  too, even when a helper omitted an explicit severity prefix.
  Standard counters such as `errors=0` and `last_error` do not trigger a flush.
- Pending output is also saved when the child's output closes or it exits.
  Fatal errors and runtime panics therefore retain their final diagnostics even
  when the message has no severity word.
- Each file rotates at 1 MiB into one `.1` archive. A collector reopens the path
  at each save, so it remains compatible with inherited copy/truncate rotation.
- Saves are synced. A power cut or a killed collector can lose the still-buffered
  routine diagnostics, up to five minutes at the default interval. The collector
  does not make settings wait for its timer.
- A storage error does not stop pipe draining or restart a healthy daemon. Once
  its buffer fills, the collector retains a bounded tail and records discarded
  bytes when storage becomes available again. Save attempts back off for five
  seconds while storage is unavailable.

The child retains its normal process name for health checks, receives shutdown
signals, and returns its original exit code to the supervisor. Linux also
terminates the direct child if the collector is killed, preventing an abandoned
microphone owner from racing its replacement. The collector is a small static C
binary rather than another audio/display runtime.

`TATER_LOG_FLUSH_MS` may override the timer for diagnostics or tests (100 through
3600000 milliseconds). Its production default is 300000 milliseconds.

## Durable settings

Screen preferences, setup files, identity, mute state, Sendspin state, and raw
BLE bonds use the shared atomic settings writer. Identical contents and modes
leave the existing file untouched. A change writes and syncs a temporary file,
renames it over the destination, and syncs its parent directory before reporting
success. Existing caller locks and file modes are retained.

Pairing keys and settings are not moved to temporary storage. This update does
not change filesystem commit intervals or Bluetooth discovery-cache policy.

## Deployment and validation

The collector and supervisor changes are part of the rootfs. Existing v5 devices
need a compatible system/rootfs OTA to activate buffered application logging;
installing only application binaries leaves the old launchers in place. Newly
built factory images include the collector. No kernel or partition-layout
change is involved. Settings deduplication also works with application-only OTA.

Regression tests cover delayed/periodic saves, split error messages, rotation,
child exit status, signal forwarding, collector death, storage failures, and
unchanged/changed settings. These are software checks; actual eMMC write-rate
reductions and long-duration behavior still need measurements on Echo hardware.
No percentage reduction or device-lifespan estimate is implied.
