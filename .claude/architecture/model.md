# Data model

Status: design sketch, draft. Last revised 2026-08-01. These entities are
server-side — the local agent and extension/webui don't keep an
independent copy, they query/cache what the server reports. (Agents *do*
separately keep their own local Session-history store the server has no
equivalent of — see "Buffer retention" under Session, below.) Storage: a
single `registry.json`, written atomically (temp file + rename) on change
— no embedded DB, given the scale (personal use, low dozens of workspaces
at most).

Terminology note: **"tmux pane"** is used for the OS-level tmux session (a
Workspace's actual long-running process) specifically to avoid colliding
with **"Session"** below, which is a different, higher-level concept.

## Repository

One bare git clone = the shared object store `workflow.md`'s worktrees
hang off.

- `id` — slug/hash of `remote_url`
- `remote_url`
- `bare_path`
- `created_at`

## Workspace

A git worktree off a Repository, on one branch, running one tool adapter.
One persistent tmux pane per Workspace, for the Workspace's whole life —
not per Session (see below). Created and torn down together with its tmux
pane (`workflow.md`'s "+ New Clone" / "Delete/stop" flow) — no state today
where a Workspace exists without a pane or vice versa.

- `id`
- `repository_id`
- `branch`
- `worktree_path`
- `adapter` — e.g. `"claude"`; persisted so a VPS restart (tmux coming
  back empty) can relaunch the right tool without re-prompting
- `tmux_pane_name`
- `created_at`

## Session

A chat conversation within a Workspace — what the VS Code extension's
"New Chat" button creates. **Not** a new tmux pane today: "New Chat" sends
`/clear` through the normal submit path, then the registry closes the
current Session's `buffer_end_offset` at the Workspace's buffer's current
write-offset and opens a new Session there. A Session's transcript is a
slice of its Workspace's one continuous output buffer between
`buffer_start_offset` and `buffer_end_offset` — no separate per-Session
buffer.

Only one Session per Workspace is ever active (`buffer_end_offset == null`)
at a time. `status` only means something for the active Session; a
Workspace's displayed status in the tree UI is its active Session's status,
not an independent field.

**Buffer retention (resolved 2026-08-01): the server always keeps only
the current Session's live buffer** in the RAM-resident structure the
resilience long-poll machinery reads from, bounded to the resilience
window (`overview.md`'s ~10-minute-blackout coverage) — that part isn't
configurable, it's what actually bounds live-buffer growth (the earlier
open question below).

What happens to a Session's buffer *after* it closes is configurable —
see "History storage" below — since disk headroom varies a lot by
deployment (this project's own VPS currently has none to spare). When
history storage is disabled, past-Session transcripts aren't kept
server-side at all, and it falls to each **agent-side** local agent (dev
machine, Android) to keep its own store of Session transcripts it
streamed while attached, for the user to browse later — per-device,
best-effort, a device that wasn't attached during a given Session has a
gap for it, not a copy. When history storage is enabled, the server
additionally becomes the canonical, cross-device copy — but this doesn't
replace each agent's own local cache, it backs it. **Agents cache
whatever history they fetch locally regardless of whether server-side
storage is on (added 2026-08-01)** — so browsing history doesn't need a
round trip every time and still works fully offline either way; the only
difference server-side storage makes is filling in the gaps a given
device missed (a Session it wasn't attached for) instead of leaving a
hole, and giving a brand-new device a full history to sync down instead
of starting empty.

- `id`
- `workspace_id`
- `buffer_start_offset`
- `buffer_end_offset` — `null` while active
- `status` — needs-attention / running / idle, from adapter pattern-matching
- `created_at`

**Future note (not built now):** if per-chat isolation ever becomes a real
separate `claude` process instead of `/clear`-in-place, `tmux_pane_name`
moves from Workspace down to Session at that point. Deliberately not
designed in now — no requirement for it today, and the migration is
contained to those two fields, not a rewrite.

## Buffer

Not a stored entity of its own — a Session's buffer is a plain
append-only file the server keeps, addressed by the offsets already on
Session above. How bytes actually get into it, added 2026-08-01:

**Streaming — `tmux pipe-pane`.** tmux can pipe everything written to a
pane into an external command as it happens:
`tmux pipe-pane -t <pane> -O 'cat >> <fifo>'`. That's pointed at a named
pipe (FIFO) the Go server itself opens and reads from, not a plain log
file directly — the server's read loop, for each chunk read: (1) appends
it to the Session's on-disk buffer file, advancing the monotonic
write-offset, and (2) wakes up any long-poll catch-up request currently
blocked waiting past that offset (the long-poll shape from "Exchange
protocol" below).

This raw stream includes ANSI escape codes (colors, cursor movement, the
box-drawn TUI) — the server never parses or emulates a terminal, it's
just bytes in, bytes out. The VS Code extension's terminal tab reuses VS
Code's own xterm.js renderer (`overview.md`'s Components section), so the
client-side terminal emulator handles rendering it, same as any real
local terminal. Adapter pattern-matching runs against this same raw
stream server-side, independently of the client-facing copy.

**Fresh attach — `tmux capture-pane`, not full replay.** A client with no
prior offset (first attach, or a gap long enough that replaying from
Session-start would be wasteful) doesn't replay the whole stream —
`tmux capture-pane -t <pane> -e -p` gives the *current* rendered screen
directly (tmux already tracks this internally, free for us), seeding the
client's terminal at the right visual state. Ordinary offset-based
catch-up then only ever has to cover bounded gaps (reconnects,
blackouts), not a whole Session from zero — this is also why the durable
buffer only needing to cover the resilience window (see "Buffer
retention" under Session above) holds up in practice.

**Open nuance — server restart while tmux panes survive it.** systemd
restarts the `res-remote` process; tmux itself is a separate long-lived
process family, so its panes can outlive the restart. The old FIFO reader
is gone when that happens, so on startup the server needs to explicitly
toggle `pipe-pane` off/on against a fresh FIFO for every Workspace it
reattaches to, rather than assume a reader is still listening. Not fully
designed yet — flagged as a required startup-reattachment step.

## History storage (optional, server-side)

Added 2026-08-01 because disk headroom varies by deployment — this
project's own VPS has none free right now, but that's a per-box fact, not
a universal constraint worth hardcoding around. Configured in
`config.yaml`, off by default (falls back to agent-only local history,
per Session above):

```yaml
storage:
  history:
    enabled: false          # default off — falls back to agent-only local history
    backend: local          # "local" | "s3"
    local:
      path: /var/lib/res-remote/history
    s3:
      endpoint: ""           # any S3-compatible endpoint, not locked to one provider
      bucket: ""
      access_key: ""
      secret_key: ""
```

- **`local`** — flush a closed Session's buffer to a compressed flat file
  on the VPS's own disk. No RAM cost, no long-poll/resilience machinery
  needed for it (it's a plain "fetch this session's history" request, not
  a live catch-up stream). Only viable when the box actually has disk to
  spare.
- **`s3`** — flush to any S3-compatible object store instead, for exactly
  the no-local-disk case. Documented default recommendation:
  **Cloudflare R2** — 10 GB storage free indefinitely (not a time-limited
  trial like AWS S3's free tier), and zero egress fees even past the free
  tier, which matters for a repeated-read workload like browsing old
  chats. Not locked to R2 specifically — any S3-compatible endpoint
  (Backblaze B2, self-hosted MinIO, etc.) works via the same config
  shape.

**Access is always proxied through the server, never direct (added
2026-08-01).** Agents don't talk to `local` disk or `s3` themselves for
either backend — a history fetch is a request over the existing
QUIC/mTLS connection, same as everything else, and the server reads from
whichever backend is configured and relays the result. Two reasons, not
just one: agents on a bad dev-machine link get the same
compression/retry resilience for history reads as everything else instead
of a raw direct-to-S3 HTTPS call with none of that; and S3
credentials/endpoints stay server-side only, never distributed to every
device's config. Backend choice is therefore invisible to clients —
switching `local` → `s3` (or providers) is a server-side config change
with no client-side impact. (Exact request/response shape for this is an
exchange-protocol concern, not resolved here.)

## Device

Added specifically for revocation: without it, kicking one compromised
device means regenerating the whole CA (breaks every device, not just
one). Populated when `res-remote client <name>` runs.

- `name`
- `cert_serial`
- `issued_at`
- `revoked`

## AdminToken

The standing enrollment credential from `res-remote init`. Store a hash,
never the plaintext.

- `token_hash`
- `created_at`
- `revoked`

## Open questions

- Session `title` — worth adding for a chat-list UI (e.g. derived from the
  first prompt), or is "Session 1 / Session 2 / ..." by creation order
  enough for now? Not decided, not blocking.
- ~~Buffer file format/retention~~ **Resolved:** server retains only the
  current Session's buffer, bounded to the resilience window — see
  Session above. Exact on-disk format (plain file with an offset index?)
  still open, but the unbounded-growth concern is gone.
- ~~Agent-side history store format/location~~ **Resolved 2026-08-01:**
  SQLite via `modernc.org/sqlite` (pure-Go, no cgo) — unlike the registry,
  history genuinely grows unbounded and benefits from real queries
  (list/paginate sessions, future text search), so the tradeoff favors a DB
  here. The cgo-free driver matters because this code runs identically on
  desktop and, via `gomobile bind`, embedded in the Android process — a
  cgo-based driver would need NDK cross-compilation per Android ABI on top
  of the desktop release matrix. Location isn't fixed at build time:
  `gomobile`-bound code has no access to Android's `Context`, so the data
  directory is injected into `pkg/agent`'s `Start(ctx, cfg)` via `cfg`
  (desktop supplies its own app-data dir, the Capacitor plugin supplies
  `Context.getFilesDir()`). Lives behind the `LocalHistoryStore` port in
  `pkg/agent/app/interfaces.go`, implemented in `pkg/agent/infra` per
  `structure.md`.
- Device revocation enforcement — presumably checked at the QUIC/mTLS
  handshake (reject if `cert_serial` is `revoked`), not yet detailed.

# Exchange protocol

Status: design sketch, draft. Last revised 2026-08-01. Builds on the
resilience model in `overview.md` ("idempotent retry, not connection
survival") and generalizes it: that model wasn't actually specific to
submit, it applies to every request/response exchange. One QUIC
connection per configured server (per `overview.md`'s Multi-server
section), independent multiplexed streams so a slow long-poll never
head-of-line-blocks an unrelated quick call — not two separate
protocols/connections, just three message shapes sharing one retry
mechanism.

## The one resilience mechanism

The client retries every request until it gets a response — no exception.
What differs is only whether the *server* needs to dedup a retry:

- **Reads are naturally idempotent.** Repeating "list workspaces" or
  "fetch session history" is harmless — the client just retries the
  identical request. No dedup token, nothing for the server to track.
- **Mutations need a dedup token.** Anything that changes state — create
  workspace, delete workspace, new session (`/clear`), git
  commit/push/pull/rebase, submit a prompt, enroll/revoke a device —
  carries a client-generated dedup ID. The server caches
  `dedup_id → response` (the actual response, not just a seen/unseen
  bit — a blind retry must get back the *same* result, e.g. the same new
  workspace's ID, not an ambiguous "already exists" error) so a retry
  after an ack-lost failure never double-applies and always resolves the
  same way. **Submit is not special** — it's just one instance of this
  general mutation pattern, not a separate mechanism.

## Three message shapes, one mechanism

1. **Long-poll read** — catch-up only: "everything since offset N" for a
   Session's live buffer. Server holds the request open until new data
   exists or a timeout elapses. A healthy connection gets a fast answer;
   a failing one times out/errors and the agent retries the *identical*
   request. This is the one place long-polling is used — it's what
   catch-up specifically needs (wait for new data), not a general
   protocol feature.
2. **Instant read** — everything else that only queries state: list
   repositories/workspaces/sessions, fetch session history, list
   devices. Answers immediately from current state, retried plainly on
   failure, no dedup needed (see above).
3. **Dedup-tokened mutation** — everything that changes state: submit,
   create/delete workspace, new session, git ops, enroll/revoke device.
   One generic envelope (request type + payload + dedup ID), not a
   bespoke shape per feature — no need to fragment further given how few
   request types this project actually has.

## Open questions

- **Dedup-cache retention window** — how long the server keeps
  `dedup_id → response` before GC'ing it. Needs to outlast any realistic
  retry gap (a multi-minute blackout) but can't be kept forever. Not
  sized yet.
- **Wire encoding** — carried over from `structure.md`: gob/JSON leaning
  for v1, no non-Go client planned. Applies to all three shapes above,
  not just catch-up/submit.
- **Exact request/response payloads per call** — this doc settles the
  shape/resilience model, not the full message catalog (e.g. history
  fetch's exact filter/pagination options). To be filled in as each
  feature is actually built.