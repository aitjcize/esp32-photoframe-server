# TLA+ specs

Models of the parts of the server where the order of database writes,
requests to a frame and restarts matters, checked with TLC: `make check-tla`
(needs Java 11+; the script fetches a pinned `tla2tools.jar` into
`specs/.tools/`).

## sync/

- `ConfigSync.tla`: the device config the server stores and pushes against
  the frame's own (`backend/internal/handler/image.go`: `applyConfigSync`
  and `pushWithoutImage` in ServeImage, `pullDeviceConfigAsync`/`pullOnce`,
  `migrateEdit`, `pushConfigAsync`, `pushIfCurrent` and `restampAfterPush`,
  `confirmDelivered`, `UpdateDeviceConfig`, `SyncDeviceConfig`;
  `service/device.go`: `RefreshDeviceFromHardware`; `service/schedules.go`:
  the schedule bindings and their pruning). The frame is the firmware's: a
  config push, X-Config-Payload (only from a server that may manage it) and
  an edit in its own web UI each apply and stamp `config_last_updated` with
  the frame's clock. A payload applies only if nothing was applied on the
  frame since the fetch asked (firmware `config_apply_as_manager`): an edit
  there while the picture downloads, or a push, wins.

  A config is abstract: which edit its plain fields, its schedules and its
  processing settings come from, and which schedule ids it has. Actors:
  dashboard saves (and unchanged saves that retry), "Sync from device",
  edits on the frame, the frame's wakes and fetches (with a picture or
  without), pulls and direct pushes that fail or time out (before or after
  the frame applied them), the frame asleep, a save waking it over Bluetooth
  before its push (`service/frame_waker.go`), server restarts. Each
  `ConfigSync_*.cfg` is one scenario: `basic`, `bindings` (schedules added
  and removed on either side), `big` (schedules too large for the payload),
  `migrate` (an edit stored in the older form, `migrateEdit`; and
  `migrate_noimage` with fetches that get no picture), `refresh`
  (Sync from device, the frame posting its config), `noimage` (at most two
  requests in flight: `FewTasks`), `noimage_big` (starting from a pending
  oversized schedule edit, the same bound), `crash` and `skew` (the frame's
  clock a second behind). Checked:
  - `NoStalePush`: the frame never applies settings older than its own
  - `NoLostEdit`: the newest edit, whole or each part of it, is held by the
    server or the frame (or is on its way)
  - `BindingsKept`: a schedule's binding goes only once the frame runs a
    config without that schedule
  - `EventuallyConverged` (`converge`, `migrate_converge`, smaller than the
    others: liveness costs more): once the edits stop, the server and the
    frame hold the newest edit and nothing stays pending
    (`config_undelivered`, `schedule_edit_pending`) while the frame keeps
    fetching

  Stamps are whole seconds of two clocks, and the frame applies whatever
  reaches it last. These windows are known and kept out of the model:
  - an edit on the frame while a fetch waits for its answer: the server
    answers, pulls or pushes on the stamp the frame sent
  - an edit on the frame while a push is on its way to it, and a save,
    refresh or push while a fetch's payload waits to be applied after the
    picture: the later one to arrive wins, even if older. A push names no
    stamp the frame could check
  - an edit on the frame while the payload of an edit in the older form
    waits (`migrate`): the payload gives way, and the frame's settings,
    newer, take only that edit's schedules
  - stamps in the same second: two edits on the frame, an edit on the frame
    and an undelivered stored edit (the stored one is sent again), or an
    edit on the frame within the seconds a stored version runs ahead of the
    clock (several saves in one second): the stored one wins. The frame
    can't stamp past its clock: a push it half applied (`proc`) then reads
    as newer than the edit it came from, and is pulled over it
  - a frame clock behind the server's (`skew` checks the rest of the sync
    with it)
  - a schedule edited on the frame while a stored one waits to be delivered
    (`schedule_edit_pending`): the stored one goes onto the frame's settings
  - an unchanged save sends the stored settings even over newer ones made on
    the frame and not yet pulled: the owner saved them
  - a restart between a push's first request and its restamp (`crash`
    checks `NoStalePush` and `BindingsKept` only): the next fetch takes the
    frame's settings for its own

  `pushConfigAsync`'s two writes after a push (the pending schedule, then
  the delivery) are taken as one: a restart between them leaves the edit
  pending, to be sent again.

To read a counterexample, run TLC on the failing config by hand:

```bash
cd specs/sync
java -cp ../.tools/tla2tools-*.jar tlc2.TLC -metadir ../.tools/states \
    -config ConfigSync_basic.cfg ConfigSync.tla
```
