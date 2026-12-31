----------------------------- MODULE ConfigSync -----------------------------
(* The device config the server stores and pushes against the frame's own
   (backend/internal/handler/image.go: ServeImage's applyConfigSync and
   pushWithoutImage, the pull in pullDeviceConfigAsync, migrateEdit,
   pushConfigAsync, pushIfCurrent, confirmDelivered, UpdateDeviceConfig,
   SyncDeviceConfig; service/device.go: RefreshDeviceFromHardware;
   service/schedules.go: the bindings and their pruning). The frame side is
   the firmware's: a config push or X-Config-Payload is applied and stamps
   config_last_updated with the frame's clock, as does an edit made on the
   frame; X-Config-Payload only from a server that may manage the frame.

   A config is abstract: c names the edit its plain fields come from, k the
   one its schedules' contents come from, s the schedule ids it has; old is
   a config without rotate_schedules (the older form). p is the processing
   settings (the palette goes the same way). Every edit gets a fresh number
   from a global counter, so a larger number is a later edit in real time;
   the ghost rc/rp/rec say which edit each copy comes from. *)
EXTENDS Integers, FiniteSets

CONSTANTS
    Sch,          \* schedule ids
    MaxEdits,     \* edits: dashboard saves, edits on the frame, refreshes
    MaxTime,      \* the server clock's last second
    Skew,         \* the frame's clock minus the server's (MinusOne for -1)
    MaxFails,     \* requests to an awake frame that fail
    MaxCrashes,   \* server restarts
    Big,          \* a payload with schedules is over the frame's buffer
    InitOld,      \* the stored config starts as an older-form edit
    InitPending,  \* it starts as a schedule edit waiting to be pushed (Big)
    NoImage,      \* a fetch may get no picture (pushWithoutImage)
    WithPost,     \* the frame may POST /api/device-config/sync
    WithRefresh,  \* the dashboard may refresh the device from hardware
    MayManage,    \* the frame takes X-Config-Payload from this server
    EditKinds     \* "c" plain fields, "k" a schedule's, "add"/"del" a schedule, "p"

MinusOne == -1

Cfg(c, k, s) == [c |-> c, k |-> k, s |-> s, old |-> FALSE]
\* StripWakeConfig: only these fields enter the sync protocol. The wake
\* target is outside the sync state, from the frame's system info.
Shared(cfg) == [c |-> cfg.c, k |-> cfg.k, s |-> cfg.s, old |-> cfg.old]
NoCfg == [c |-> 0, k |-> 0, s |-> {}, old |-> TRUE]   \* no snapshot known
Mixed == -1     \* schedules merged from a snapshot the frame no longer had

NoPl == [c |-> 0, k |-> 0, s |-> {}, mode |-> "nopl", sk |-> 0, ss |-> {}, p |-> 0, rec |-> 0,
         ver |-> 0, t |-> 0]

VARIABLES
    now,      \* the server's clock
    db,       \* the device row and its bindings
    fr,       \* the frame
    fx,       \* the frame's image fetch: idle, sent (the frame's timestamp,
              \* the row loaded for pushWithoutImage), got (the payload)
    tasks,    \* server goroutines and in-flight requests
    locked,   \* the frame's mutex (FrameSyncLock): pushes, pulls, refreshes
    tried,    \* mayPull's memory of a pull try (in memory)
    nid,      \* the next edit number
    want,     \* the newest edit's whole settings, and the newest of each part (ghost)
    fails, crashes,
    stale,    \* the frame applied settings older than its own (ghost)
    badPrune, \* a binding of a schedule the frame runs was pruned (ghost)
    ids       \* the schedule ids given out (ids are never reused)

vars == <<now, db, fr, fx, tasks, locked, tried, nid, want, fails, crashes, stale, badPrune, ids>>

\* An edit's settings as a whole, and the part it changed (plain fields,
\* schedules, processing): either the whole newest edit is kept, or the
\* newest of each part (one version covers all the settings, but a part
\* edited on one side only may come through on its own)
All(cfg, p) == [w |-> [cfg |-> cfg, p |-> p], c |-> cfg.c,
                ks |-> [k |-> cfg.k, s |-> cfg.s, old |-> cfg.old], p |-> p]
Part(kind, cfg, p) ==
    [w |-> [cfg |-> cfg, p |-> p],
     c |-> IF kind = "c" THEN cfg.c ELSE want.c,
     ks |-> IF kind \in {"k", "add", "del"} THEN [k |-> cfg.k, s |-> cfg.s, old |-> cfg.old]
            ELSE want.ks,
     p |-> IF kind = "p" THEN p ELSE want.p]

Init1 == Cfg(1, 1, {1})
NoD == [cfg |-> NoCfg, p |-> 0, ver |-> 0, und |-> FALSE, sep |-> FALSE,
        fcfg |-> NoCfg, fver |-> 0, bind |-> {}, rec |-> 0]
\* No fetch on its way; rc and rp: the edits the frame had when it asked
NoFx == [ph |-> "idle", d |-> NoD, t |-> 0, pl |-> NoPl, rc |-> 0, rp |-> 0]

Init ==
    /\ now = 3
    /\ fr = [cfg |-> Init1, p |-> 1, ts |-> 2 + Skew, rc |-> 1, rp |-> 1, up |-> FALSE]
    /\ IF InitOld
       THEN \* An edit stored for the frame's older firmware, not delivered
            /\ db = [cfg |-> [c |-> 2, k |-> 2, s |-> {}, old |-> TRUE], p |-> 1, ver |-> 3,
                     und |-> TRUE, sep |-> FALSE, fcfg |-> NoCfg, fver |-> 0, bind |-> {}, rec |-> 2]
            /\ want = All([c |-> 2, k |-> 2, s |-> {}, old |-> TRUE], 1)
            /\ nid = 3
       ELSE IF InitPending
       THEN \* A schedule added, too large for the payload, the rest sent
            /\ db = [cfg |-> Cfg(1, 2, {1, 2}), p |-> 1, ver |-> 3, und |-> TRUE, sep |-> TRUE,
                     fcfg |-> Init1, fver |-> 2, bind |-> {1}, rec |-> 2]
            /\ want = All(Cfg(1, 2, {1, 2}), 1)
            /\ nid = 3
       ELSE /\ db = [cfg |-> Init1, p |-> 1, ver |-> 2 + Skew, und |-> FALSE, sep |-> FALSE,
                     fcfg |-> Init1, fver |-> 2 + Skew, bind |-> {1}, rec |-> 1]
            /\ want = All(Init1, 1)
            /\ nid = 2
    /\ fx = NoFx
    /\ tasks = {} /\ locked = FALSE /\ tried = FALSE
    /\ fails = 0 /\ crashes = 0 /\ stale = FALSE /\ badPrune = FALSE
    /\ ids = IF InitPending THEN {1, 2} ELSE {1}

Max(a, b) == IF a > b THEN a ELSE b
FrameNow == now + Skew

----------------------------------------------------------------------------
(* The row's writes *)

\* PruneScheduleBindings: the bindings of schedules configRaw lacks go; a
\* config without rotate_schedules prunes nothing
PruneFor(d, cfg) == IF cfg.old THEN d ELSE [d EXCEPT !.bind = d.bind \cap cfg.s]

\* pruneUntilDelivered: the frame's last known schedules stay too
PruneUntil(d, cfg, fcfg) ==
    IF fcfg.old \/ cfg.old THEN d ELSE [d EXCEPT !.bind = d.bind \cap (cfg.s \cup fcfg.s)]

\* confirmDelivered(version, stored, frameTS): only onto those settings
Confirm(d, v, cfg, p, t) ==
    IF d.ver = v /\ d.cfg = cfg /\ d.p = p
    THEN IF cfg.old THEN [d EXCEPT !.und = FALSE]
         ELSE PruneFor([d EXCEPT !.und = FALSE, !.fcfg = cfg, !.fver = t, !.sep = FALSE], cfg)
    ELSE d

\* setScheduleEditPending, and the Update guarded the same way
SetSep(d, D, v) ==
    IF D.sep # v /\ d.ver = D.ver /\ d.cfg = D.cfg THEN [d EXCEPT !.sep = v] ELSE d

----------------------------------------------------------------------------
(* Tasks: a direct push (pushIfCurrent then confirmDelivered), a pull, a
   refresh *)

Task(kind, step, ver, cfg, p, rec, async, D, t, keep) ==
    [kind |-> kind, step |-> step, ver |-> ver, cfg |-> cfg, p |-> p, rec |-> rec,
     async |-> async, d |-> D, t |-> t, keep |-> keep, rc |-> NoCfg, rrec |-> 0]

PushTask(ver, cfg, p, rec, async) == Task("push", "lock", ver, cfg, p, rec, async, NoD, 0, FALSE)
\* A dashboard save's push: to a sleeping frame with Bluetooth wake, it wakes
\* the frame first (FrameWaker.EnsureAwake), before it takes any lock
SavePushes(ver, cfg, p, rec) ==
    LET t == PushTask(ver, cfg, p, rec, FALSE)
    IN {t} \cup (IF fr.up THEN {} ELSE {[t EXCEPT !.step = "wake"]})
AsyncTask(D) == PushTask(D.ver, D.cfg, D.p, D.rec, TRUE)
PullTask(D, t, keep) == Task("pull", "cfg", 0, NoCfg, 0, 0, FALSE, D, t, keep)

----------------------------------------------------------------------------
(* What the server answers an image fetch: from the row D (loaded again
   once the picture is rendered), the frame's X-Config-Last-Updated T and the
   row d0 the guarded writes go onto. The frame sends X-Config-Format 2. *)

\* buildConfigPayload's rotate_schedules for a format-2 frame: only what
\* differs from the snapshot, when the snapshot is of the frame's version
SchedMode(D, T) ==
    IF ~(D.fver > 0 /\ D.fver = T /\ ~D.fcfg.old) THEN "full"
    ELSE IF D.fcfg.s = D.cfg.s /\ D.fcfg.k = D.cfg.k THEN "none"
    ELSE "delta"

Payload(D, mode) ==
    [c |-> D.cfg.c, k |-> D.cfg.k, s |-> D.cfg.s, mode |-> mode, sk |-> D.fcfg.k,
     ss |-> D.fcfg.s, p |-> D.p, rec |-> D.rec, ver |-> D.ver, t |-> 0]

Ans(d, pl, spawn, tr) == [db |-> d, pl |-> pl, spawn |-> spawn, tried |-> tr]

\* applyConfigSync. unread: the stored config is from before the frame got
\* firmware with status_url, so the frame's own is read again (lacksStatusURL);
\* which fetch that is stays open
Sync(D, T, d0, tr, unread) ==
    LET newer == D.ver > 0 /\ D.ver > T IN
    IF D.cfg.old
    THEN \* the stored schedule is in a form the frame refuses
         LET keepEdit == newer \/ D.sep
             d1 == IF newer THEN SetSep(d0, D, TRUE)
                   ELSE IF D.und /\ T > 0 THEN Confirm(d0, D.ver, D.cfg, D.p, T)
                   ELSE d0
         IN Ans(d1, IF newer THEN Payload(D, "nosched") ELSE NoPl,
                IF ~tr THEN {PullTask(D, T, keepEdit)} ELSE {}, TRUE)
    ELSE IF T > D.ver /\ ~D.sep
    THEN \* the frame has edits: pulled
         Ans(d0, NoPl, {PullTask(D, T, FALSE)}, tr)
    ELSE IF T > D.ver
    THEN \* a schedule waits to be pushed, and the frame has edits since the
         \* rest of its edit: the frame's settings, with the schedules moved
         \* onto them (migrateEdit with ScheduleOnto)
         Ans(d0, NoPl, IF ~tr THEN {PullTask(D, T, TRUE)} ELSE {}, TRUE)
    \* A frame stamped in the same second as an undelivered edit may have
    \* stamped it applying part of a failed push: sent the edit again
    ELSE IF ~D.sep /\ (D.ver < T \/ (D.ver = T /\ ~D.und))
    THEN LET read == unread /\ ~D.und /\ ~tr
         IN Ans(IF D.und /\ T > 0 THEN Confirm(d0, D.ver, D.cfg, D.p, T) ELSE d0, NoPl,
                IF read THEN {PullTask(D, T, FALSE)} ELSE {}, tr \/ read)
    ELSE LET mode == SchedMode(D, T) IN
         IF Big /\ mode # "none"
         THEN \* the rest now, the schedules pushed directly
              Ans(SetSep(d0, D, TRUE), Payload(D, "nosched"),
                  IF ~tr THEN {AsyncTask(D)} ELSE {}, TRUE)
         ELSE Ans(IF D.sep THEN SetSep(d0, D, FALSE) ELSE d0, Payload(D, mode), {}, tr)

\* pushWithoutImage
NoImageAns(D, T, d0, tr) ==
    IF (D.ver > T \/ D.sep \/ (D.und /\ D.ver = T)) /\ ~tr
    THEN \* an edit in the older form, or a pending schedule on a newer
         \* frame: moved onto the frame's settings by a pull
         Ans(d0, NoPl, IF D.cfg.old \/ (D.sep /\ T > D.ver) THEN {PullTask(D, T, TRUE)}
                       ELSE {AsyncTask(D)}, TRUE)
    ELSE Ans(d0, NoPl, {}, tr)

----------------------------------------------------------------------------
(* The frame applying settings: each stamps its timestamp *)

\* Settings from edit rec over the frame's own from edit r
Older(rec, r) == rec < r

ApplyProc(f, p, rec) == [f EXCEPT !.p = p, !.rp = rec, !.ts = FrameNow]

\* POST /api/config with a whole config; a config in the older form is
\* refused (400) after its other fields applied, and stamps nothing
ApplyCfg(f, cfg, rec) ==
    IF cfg.old THEN [f EXCEPT !.cfg.c = cfg.c]
    ELSE [f EXCEPT !.cfg = cfg, !.rc = rec, !.ts = FrameNow]

ApplyPayload(f, pl) ==
    LET s == f.cfg
        sched == CASE pl.mode = "full" -> [s EXCEPT !.k = pl.k, !.s = pl.s]
                   [] pl.mode = "delta" ->
                        \* fields left out keep the frame's values: right
                        \* where the snapshot or the stored edit has them
                        [s EXCEPT !.k = IF s.k \in {pl.sk, pl.k} THEN pl.k ELSE Mixed,
                                  !.s = pl.s]
                   [] OTHER -> s
    IN [f EXCEPT !.cfg = [sched EXCEPT !.c = pl.c], !.p = pl.p, !.rc = pl.rec,
                 !.rp = pl.rec, !.ts = FrameNow]

----------------------------------------------------------------------------
(* The frame *)

Wake == ~fr.up /\ fr' = [fr EXCEPT !.up = TRUE]
        /\ UNCHANGED <<now, db, fx, tasks, locked, tried, nid, want, fails, crashes, stale>>

\* It sleeps once nothing keeps it up: a server asking it to stay for a pull
\* or push gets it for those (each may fail, MaxFails)
Sleep == fr.up /\ fx.ph = "idle" /\ tasks = {} /\ fr' = [fr EXCEPT !.up = FALSE]
         /\ UNCHANGED <<now, db, fx, tasks, locked, tried, nid, want, fails, crashes, stale>>

\* A push takes a free mutex at once (the goroutine is running): no fetch,
\* minutes apart, starts in between
FetchStart ==
    /\ fr.up /\ fx.ph = "idle"
    /\ ~(~locked /\ \E t \in tasks : t.kind = "push" /\ t.step = "lock")
    /\ fx' = [ph |-> "sent", d |-> IF NoImage THEN db ELSE NoD, t |-> fr.ts, pl |-> NoPl,
              rc |-> fr.rc, rp |-> fr.rp]
    /\ UNCHANGED <<now, db, fr, tasks, locked, tried, nid, want, fails, crashes, stale>>

FetchEnd ==
    /\ fx.ph = "sent"
    /\ \E noImg \in IF NoImage THEN BOOLEAN ELSE {FALSE}, unread \in BOOLEAN :
        \* applyConfigSync decides on the row as it is now, not as loaded when
        \* the request came in (a save and its push may land during the render)
        LET a == IF noImg THEN NoImageAns(fx.d, fx.t, db, tried) ELSE Sync(db, fx.t, db, tried, unread)
           \* one pull per frame at a time (startPull)
           pulling == \E t \in tasks : t.kind = "pull"
        IN /\ db' = a.db /\ tried' = a.tried
           /\ tasks' = tasks \cup {x \in a.spawn : x.kind # "pull" \/ ~pulling}
           /\ fx' = [fx EXCEPT !.ph = "got", !.pl = a.pl]
    /\ UNCHANGED <<now, fr, locked, nid, want, fails, crashes, stale>>

\* After the picture: X-Config-Payload, if the server may manage the frame
\* and nothing was applied on the frame since it asked (an edit there or a
\* push wins; config_apply_as_manager)
FrameApply ==
    /\ fx.ph = "got"
    \* Nor amid a direct push's requests: a push names no edit (README)
    /\ ~\E t \in tasks : t.kind = "push" /\ t.step = "cfg"
    /\ IF fx.pl.mode # "nopl" /\ MayManage /\ fr.rc = fx.rc /\ fr.rp = fx.rp /\ fr.ts = fx.t
       THEN LET older == (Older(fx.pl.rec, fr.rc) \/ Older(fx.pl.rec, fr.rp))
                          /\ (ApplyPayload(fr, fx.pl).cfg # fr.cfg \/ fx.pl.p # fr.p)
                \* the frame's stamp and the stored edit's version in the same
                \* second: no telling which was later, the server's wins
                tie == fx.pl.ver = fx.t
            IN /\ fr' = ApplyPayload(fr, fx.pl)
               /\ stale' = (stale \/ (older /\ ~tie))
               /\ want' = IF older /\ tie THEN All(fr'.cfg, fr'.p) ELSE want
       ELSE UNCHANGED <<fr, stale, want>>
    /\ fx' = NoFx
    /\ UNCHANGED <<now, db, tasks, locked, tried, nid, fails, crashes>>

\* The owner edits the frame's settings in its own web UI
FreshId == CHOOSE i \in Sch : i \notin ids
Edited(cfg, kind, n) ==
    CASE kind = "c" -> [cfg EXCEPT !.c = n]
      [] kind = "k" -> [cfg EXCEPT !.k = n]
      [] kind = "add" -> [cfg EXCEPT !.k = n, !.s = cfg.s \cup {FreshId}]
      [] kind = "del" -> [cfg EXCEPT !.k = n, !.s = cfg.s \ {CHOOSE i \in cfg.s : TRUE}]
Kinds(cfg) == EditKinds \cap (
    {"c", "k", "p"}
    \cup (IF ids # Sch THEN {"add"} ELSE {})
    \cup (IF cfg.s # {} THEN {"del"} ELSE {}))

\* Not while a fetch waits for its answer or a push or pull is on its way:
\* the server answers, pulls or pushes on the stamp it was sent; a push
\* already sent races it, and the frame applies whichever comes last; or it
\* lands in a pull after its first read, in the second the pull records
\* (README). After the answer, while the picture downloads, the payload
\* gives way to it; but not while an edit in the older form waits to move
\* over: the frame's settings, newer, take its schedules only (README).
OwnerEdit ==
    /\ fr.up /\ nid <= MaxEdits
    /\ fx.ph # "sent" /\ ~\E t \in tasks : t.kind \in {"push", "pull"}
    /\ fx.ph = "got" => ~db.cfg.old
    \* Stamps are whole seconds: one in the same second as the frame's last,
    \* or not past a stored version run ahead of the clock (several writes
    \* in a second), reads as older (README)
    /\ FrameNow > fr.ts /\ FrameNow > db.ver
    /\ \E kind \in Kinds(fr.cfg) :
        \* A stored schedule waiting to be delivered (schedule_edit_pending:
        \* the rest of its edit sent) goes onto the frame's settings whatever
        \* the frame's timestamp says: a schedule edited on the frame
        \* meanwhile loses to it (README)
        LET f1 == IF kind = "p" THEN [fr EXCEPT !.p = nid, !.rp = nid]
                  ELSE [fr EXCEPT !.cfg = Edited(fr.cfg, kind, nid), !.rc = nid]
        IN /\ ~(db.sep /\ kind \in {"k", "add", "del"})
           /\ fr' = [f1 EXCEPT !.ts = FrameNow]
           /\ want' = Part(kind, fr'.cfg, fr'.p)
           /\ ids' = IF kind = "add" THEN ids \cup {FreshId} ELSE ids
    /\ nid' = nid + 1
    /\ UNCHANGED <<now, db, fx, tasks, locked, tried, fails, crashes, stale>>

\* POST /api/device-config/sync (no firmware sends it; any token holder can):
\* taken only when newer than the stored version, decided under the frame's
\* mutex (not amid a push, before it restamps)
FramePost ==
    /\ WithPost /\ fr.up /\ ~locked /\ fr.ts > db.ver
    /\ db' = PruneFor([db EXCEPT !.cfg = Shared(fr.cfg), !.fcfg = Shared(fr.cfg), !.fver = fr.ts, !.sep = FALSE,
                                 !.p = fr.p, !.ver = fr.ts, !.und = FALSE,
                                 !.rec = Max(fr.rc, fr.rp)], fr.cfg)
    /\ UNCHANGED <<now, fr, fx, tasks, locked, tried, nid, want, fails, crashes, stale>>

----------------------------------------------------------------------------
(* The dashboard *)

\* Not while a fetch's payload waits to be applied: the frame stamps it with
\* its clock when it does, later than this save's version, and the next
\* fetch takes the payload's older settings for the frame's own (README)
NoPayloadOut == fx.ph # "got"

\* UpdateDeviceConfig with a change: stored with a version of its own, then
\* pushed
DashSave ==
    /\ ~db.cfg.old /\ nid <= MaxEdits /\ NoPayloadOut
    /\ \E kind \in Kinds(db.cfg) :
        LET cfg == IF kind = "p" THEN db.cfg ELSE Edited(db.cfg, kind, nid)
            p == IF kind = "p" THEN nid ELSE db.p
            v == Max(now, db.ver + 1)
            d1 == [db EXCEPT !.cfg = cfg, !.p = p, !.ver = v, !.und = TRUE, !.sep = FALSE,
                             !.rec = nid]
        IN /\ db' = PruneUntil(d1, cfg, db.fcfg)
           /\ \E t \in SavePushes(v, cfg, p, nid) : tasks' = tasks \cup {t}
           /\ want' = Part(kind, cfg, p)
           /\ ids' = IF kind = "add" THEN ids \cup {FreshId} ELSE ids
    /\ nid' = nid + 1
    /\ UNCHANGED <<now, fr, fx, locked, tried, fails, crashes, stale>>

\* A save that changes nothing retries what is still undelivered. Only
\* while the frame has nothing newer: else it sends the dialog's (stored)
\* settings over the frame's own edit, the owner's call (README)
DashRetry ==
    /\ ~db.cfg.old /\ (db.und \/ db.sep) /\ NoPayloadOut /\ fr.ts <= db.ver
    /\ nid <= MaxEdits /\ nid' = nid + 1   \* bounded like the edits
    /\ \E t \in SavePushes(db.ver, db.cfg, db.p, db.rec) : tasks' = tasks \cup {t}
    /\ UNCHANGED <<now, db, fr, fx, locked, tried, want, fails, crashes, stale>>

\* A schedule shown in the dashboard gets a source of its own, photos or a page
Bind ==
    /\ ~db.cfg.old
    /\ \E i \in db.cfg.s \ db.bind : db' = [db EXCEPT !.bind = db.bind \cup {i}]
    /\ UNCHANGED <<now, fr, fx, tasks, locked, tried, nid, want, fails, crashes, stale>>

\* RefreshDeviceFromHardware: reads the frame, then saves the row it loaded
\* with the frame's settings (the owner chose the frame's over the stored)
Refresh ==
    /\ WithRefresh /\ nid <= MaxEdits
    /\ tasks' = tasks \cup {Task("refresh", "cfg", 0, NoCfg, 0, nid, FALSE, db, 0, FALSE)}
    /\ nid' = nid + 1
    /\ UNCHANGED <<now, db, fr, fx, locked, tried, want, fails, crashes, stale>>

----------------------------------------------------------------------------
(* Task steps *)

Fail == fails < MaxFails /\ fails' = fails + 1
NoFail == UNCHANGED fails
Done(t) == tasks' = tasks \ {t}
Next1(t, t2) == tasks' = (tasks \ {t}) \cup {t2}

\* The push's settings are the stored ones (version, config, processing)
Current(t) == db.ver = t.ver /\ db.cfg = t.cfg /\ db.p = t.p

\* The frame answers: woken, or up by itself meanwhile, when a fetch may have
\* come first. Or it can't be woken, and the edit waits for the next fetch.
PushWake(t) ==
    /\ t.kind = "push" /\ t.step = "wake"
    /\ \/ fr' = [fr EXCEPT !.up = TRUE] /\ Next1(t, [t EXCEPT !.step = "lock"])
       \/ ~fr.up /\ Done(t) /\ UNCHANGED fr
    /\ UNCHANGED <<now, db, fx, locked, tried, nid, want, fails, crashes, stale>>

\* pushIfCurrent: under the mutex, while its settings are stored
PushLock(t) ==
    /\ t.kind = "push" /\ t.step = "lock" /\ ~locked
    /\ IF Current(t)
       THEN \* the frame's config is about to change: the snapshot is of no
            \* version it will report (a fetch answered meanwhile sends whole
            \* schedules)
            /\ locked' = TRUE /\ Next1(t, [t EXCEPT !.step = "proc"])
            /\ db' = [db EXCEPT !.fver = 0]
       ELSE UNCHANGED <<locked, db>> /\ Done(t)   \* superseded
    /\ UNCHANGED <<now, fr, fx, tried, nid, want, fails, crashes, stale>>

\* A failed request ends the push; pushConfigAsync tries again until its
\* deadline
PushFailed(t) ==
    /\ locked' = FALSE
    /\ IF t.async THEN Next1(t, [t EXCEPT !.step = "lock"]) \/ Done(t) ELSE Done(t)

\* Each request of a push stamps the frame with its clock. A push that failed,
\* or whose edit was replaced while it ran, leaves the stored edit, if
\* undelivered, restamped at least to now (restampAfterPush): else the next
\* fetch would take the frame's stamp for an edit made on it and pull its
\* settings over the stored edit. A retry goes on at the new version.
Restamped(t) == db.und /\ db.ver < now
Restamp(t) ==
    LET cur == Current(t)
    IN /\ db' = (IF Restamped(t) THEN [db EXCEPT !.ver = now] ELSE db)
       /\ locked' = FALSE
       /\ LET t2 == [t EXCEPT !.step = "lock", !.ver = IF cur /\ Restamped(t) THEN now ELSE t.ver]
          IN IF t.async THEN Next1(t, t2) \/ Done(t) ELSE Done(t)

\* pushIfCurrent's check and its first request go out together (a fetch
\* can't complete in between): a push whose edit was replaced in between
\* stops there
PushGone(t) ==
    /\ t.kind = "push" /\ t.step = "proc" /\ ~(Current(t))
    /\ locked' = FALSE /\ Done(t)
    /\ UNCHANGED <<now, db, fr, fx, tried, nid, want, fails, crashes, stale>>

\* The processing settings, then the config (pushStored)
PushStep(t) ==
    /\ t.kind = "push" /\ t.step \in {"proc", "cfg"}
    \* None starts between a fetch's answer and the frame applying its
    \* payload: the frame applies whichever comes last (README)
    /\ (t.step = "proc" => fx.ph # "got" /\ Current(t))
    /\ LET f1 == IF t.step = "proc" THEN ApplyProc(fr, t.p, t.rec) ELSE ApplyCfg(fr, t.cfg, t.rec)
           old == IF t.step = "proc" THEN Older(t.rec, fr.rp) /\ t.p # fr.p
                  ELSE ~t.cfg.old /\ Older(t.rec, fr.rc) /\ t.cfg # fr.cfg
           ok == t.step = "proc" \/ ~t.cfg.old
       IN \/ \* not up, or the request lost
             /\ (~fr.up /\ NoFail) \/ (fr.up /\ Fail)
             /\ Restamp(t) /\ UNCHANGED <<fr, stale, tried>>
          \/ \* applied, the answer lost
             /\ fr.up /\ Fail /\ fr' = f1 /\ stale' = (stale \/ old)
             /\ Restamp(t) /\ UNCHANGED tried
          \/ /\ fr.up /\ NoFail /\ fr' = f1 /\ stale' = (stale \/ old)
             /\ IF ~ok THEN Restamp(t) /\ UNCHANGED tried
                ELSE IF t.step = "proc" THEN Next1(t, [t EXCEPT !.step = "cfg"])
                                            /\ UNCHANGED <<locked, db, tried>>
                ELSE \* delivered: confirmDelivered (and pushConfigAsync's
                     \* clearing of the pending schedule before it), or the
                     \* restamp when the edit was replaced meanwhile
                     LET cur == Current(t)
                         d1 == IF t.async /\ cur THEN [db EXCEPT !.sep = FALSE] ELSE db
                     IN /\ locked' = FALSE /\ Done(t)
                        /\ db' = IF cur THEN Confirm(d1, t.ver, t.cfg, t.p, 0)
                                 ELSE IF Restamped(t) THEN [db EXCEPT !.ver = now] ELSE db
                        /\ tried' = IF t.async THEN FALSE ELSE tried
    /\ UNCHANGED <<now, fx, nid, want, crashes>>

\* pullDeviceConfigAsync: GET /api/config, retried until the deadline. Each
\* try (pullOnce) holds the frame's mutex through its store, so it reads no
\* frame halfway through a push, nor stores before a failed one restamps
PullCfg(t) ==
    /\ t.kind = "pull" /\ t.step = "cfg" /\ ~locked
    /\ \/ /\ fr.up /\ NoFail
          /\ Next1(t, [t EXCEPT !.step = IF t.keep THEN "migrate" ELSE "proc",
                                !.rc = Shared(fr.cfg), !.rrec = fr.rc])
          /\ locked' = ~t.keep
       \/ /\ (~fr.up /\ NoFail) \/ (fr.up /\ Fail)
          /\ Done(t) /\ UNCHANGED locked
    /\ UNCHANGED <<now, db, fr, fx, tried, nid, want, crashes, stale>>

\* Its processing settings (and palette), and the store onto the row it was
\* asked for; only all of them together: one that fails is tried again, as
\* the next fetch would anyway
PullStore(t) ==
    /\ t.kind = "pull" /\ t.step = "proc"
    /\ LET D == t.d
           cur == db.ver = D.ver /\ db.cfg = D.cfg
       IN \/ /\ fr.up /\ NoFail
             /\ LET d1 == [db EXCEPT !.cfg = t.rc, !.fcfg = t.rc, !.fver = t.t, !.ver = t.t,
                                     !.rec = Max(t.rrec, fr.rp), !.p = fr.p, !.und = FALSE]
                IN /\ db' = IF cur THEN PruneFor(d1, t.rc) ELSE db
                   /\ tried' = IF cur THEN FALSE ELSE tried
          \/ /\ (~fr.up /\ NoFail) \/ (fr.up /\ Fail)
             /\ UNCHANGED <<db, tried>>
    /\ Done(t) /\ locked' = FALSE
    /\ UNCHANGED <<now, fr, fx, nid, want, crashes, stale>>

\* migrateEdit: the stored edit moved onto the frame's schedules, then pushed
PullMigrate(t) ==
    /\ t.kind = "pull" /\ t.step = "migrate"
    /\ LET D == t.d
           v == Max(Max(now, D.ver + 1), t.t + 1)
           \* A frame newer than the stored edit has had the rest of it, and
           \* may have edits of its own since: only the schedule moves over
           newer == t.t > D.ver
           mig == Cfg(IF newer THEN t.rc.c ELSE D.cfg.c, D.cfg.k,
                      IF D.cfg.old THEN t.rc.s ELSE D.cfg.s)
           p == IF newer THEN fr.p ELSE D.p
           rec == IF newer THEN Max(D.rec, Max(t.rrec, fr.rp)) ELSE D.rec
           cur == db.ver = D.ver /\ db.cfg = D.cfg
           d1 == [db EXCEPT !.cfg = mig, !.p = p, !.ver = v, !.und = TRUE, !.sep = FALSE,
                            !.fcfg = t.rc, !.fver = t.t, !.rec = rec]
       IN IF cur
          THEN /\ db' = PruneUntil(d1, mig, t.rc)
               /\ tried' = FALSE
               /\ Next1(t, PushTask(v, mig, p, rec, FALSE))
          ELSE UNCHANGED <<db, tried>> /\ Done(t)
    /\ UNCHANGED <<now, fr, fx, locked, nid, want, fails, crashes, stale>>

\* RefreshDeviceFromHardware: GET /api/config, then the processing settings
\* and the Save of the row with them, all under the frame's mutex (the row
\* loaded under it)
RefreshCfg(t) ==
    /\ t.kind = "refresh" /\ t.step = "cfg" /\ ~locked
    /\ \/ /\ fr.up /\ NoFail /\ locked' = TRUE
          /\ Next1(t, [t EXCEPT !.step = "save", !.rc = Shared(fr.cfg), !.rrec = fr.rc, !.d = db])
       \/ ((~fr.up /\ NoFail) \/ (fr.up /\ Fail)) /\ Done(t) /\ UNCHANGED locked
    /\ UNCHANGED <<now, db, fr, fx, tried, nid, want, crashes, stale>>

RefreshSave(t) ==
    /\ t.kind = "refresh" /\ t.step = "save" /\ NoPayloadOut
    /\ \/ /\ fr.up /\ NoFail
          /\ db' = PruneFor([t.d EXCEPT !.cfg = t.rc, !.sep = FALSE, !.fcfg = t.rc, !.fver = 0,
                                        !.p = fr.p, !.und = FALSE, !.rec = Max(t.rrec, fr.rp),
                                        !.bind = db.bind], t.rc)
          \* the owner chose the frame's settings, whatever they are now
          /\ want' = All(fr.cfg, fr.p)
       \/ ((~fr.up /\ NoFail) \/ (fr.up /\ Fail)) /\ UNCHANGED <<db, want>>
    /\ Done(t) /\ locked' = FALSE
    /\ UNCHANGED <<now, fr, fx, tried, nid, crashes, stale>>

TaskStep(t) ==
    \/ PushWake(t) \/ PushLock(t) \/ PushGone(t) \/ PushStep(t)
    \/ PullCfg(t) \/ PullStore(t) \/ PullMigrate(t)
    \/ RefreshCfg(t) \/ RefreshSave(t)

----------------------------------------------------------------------------
(* The server's restarts and time *)

Crash ==
    /\ crashes < MaxCrashes
    /\ crashes' = crashes + 1
    /\ tasks' = {} /\ locked' = FALSE /\ tried' = FALSE
    /\ fx' = IF fx.ph = "sent" THEN NoFx ELSE fx
    /\ UNCHANGED <<now, db, fr, nid, want, fails, stale>>

\* mayPull's three hours pass
Forget == tried /\ ~(\E t \in tasks : t.kind = "pull")
          /\ tried' = FALSE
          /\ UNCHANGED <<now, db, fr, fx, tasks, locked, nid, want, fails, crashes, stale>>

Tick == now < MaxTime /\ now' = now + 1
        /\ UNCHANGED <<db, fr, fx, tasks, locked, tried, nid, want, fails, crashes, stale>>

\* The clock runs out at MaxTime; between fetches the timestamps in use are
\* renumbered by rank, which keeps every comparison the code makes
\* (their order, equality, and v + 1 against now), so time can go on
Rank(v, S) == IF v = 0 THEN 0 ELSE Cardinality({u \in S : u < v}) + 1
Epoch ==
    /\ now = MaxTime /\ fx.ph = "idle"
    /\ LET S == ({db.ver, db.fver, fr.ts, now}
                 \cup UNION {{t.ver, t.t, t.d.ver, t.d.fver} : t \in tasks}) \ {0}
           R(v) == Rank(v, S)
       IN /\ R(now) < now
          /\ now' = R(now)
          /\ db' = [db EXCEPT !.ver = R(db.ver), !.fver = R(db.fver)]
          /\ fr' = [fr EXCEPT !.ts = R(fr.ts)]
          /\ tasks' = {[t EXCEPT !.ver = R(t.ver), !.t = R(t.t),
                                 !.d = [t.d EXCEPT !.ver = R(t.d.ver), !.fver = R(t.d.fver)]]
                       : t \in tasks}
    /\ UNCHANGED <<fx, locked, tried, nid, want, fails, crashes, stale>>

\* A binding pruned while the frame runs its schedule
PruneCheck == badPrune' = (badPrune \/ ((db.bind \ db'.bind) \cap fr'.cfg.s # {}))

Edits == OwnerEdit \/ DashSave

Others ==
    /\ \/ Wake \/ Sleep \/ FetchStart \/ FetchEnd \/ FrameApply \/ FramePost
       \/ DashRetry \/ Bind \/ Refresh
       \/ \E t \in tasks : TaskStep(t)
       \/ Crash \/ Forget \/ Tick \/ Epoch
    /\ UNCHANGED ids

Next == (Edits \/ Others) /\ PruneCheck

F(A) == A /\ UNCHANGED ids /\ PruneCheck
Fairness ==
    /\ WF_vars(F(Wake)) /\ SF_vars(F(FetchStart)) /\ WF_vars(F(FetchEnd))
    /\ WF_vars(F(FrameApply))
    /\ SF_vars(F(\E t \in tasks : TaskStep(t)))
    \* steps that stay enabled once reached don't wait behind the others
    /\ WF_vars(F(\E t \in tasks : PullMigrate(t)))
    /\ WF_vars(F(Forget)) /\ WF_vars(F(Tick)) /\ SF_vars(F(Epoch))

Spec == Init /\ [][Next]_vars /\ Fairness

----------------------------------------------------------------------------
(* Checked *)

\* The frame never applies settings older than the ones it has
NoStalePush == ~stale

\* A binding goes only once the frame runs a config without its schedule
BindingsKept == ~badPrune

\* The newest edit is held by the row or the frame (or is on its way)
\* A stored edit in the older form is held by its schedules moved over
SameCfg(cfg, w) == cfg.c = w.c /\ cfg.k = w.k /\ (w.old \/ cfg.s = w.s)
Holds(cfg, p) ==
    \/ SameCfg(cfg, want.w.cfg) /\ p = want.w.p
    \/ SameCfg(cfg, [c |-> want.c, k |-> want.ks.k, s |-> want.ks.s, old |-> want.ks.old])
       /\ p = want.p
NoLostEdit ==
    \/ Holds(db.cfg, db.p) \/ Holds(fr.cfg, fr.p)
    \/ \E t \in tasks : t.kind = "push" /\ Holds(t.cfg, t.p)
    \/ fx.ph = "got" /\ Holds([c |-> fx.pl.c, k |-> fx.pl.k, s |-> fx.pl.s], fx.pl.p)

\* Both sides hold the newest edit, nothing left pending
Converged ==
    /\ ~db.und /\ ~db.sep /\ ~db.cfg.old
    /\ Holds(db.cfg, db.p) /\ fr.cfg = db.cfg /\ fr.p = db.p

EventuallyConverged == <>[]Converged

\* A bound for the scenarios that would grow too large: two requests or
\* goroutines in flight at most
FewTasks == Cardinality(tasks) <= 2

=============================================================================
