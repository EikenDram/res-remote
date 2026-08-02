# ResRemote — code structure

Status: design sketch, draft. Last revised 2026-08-01. Proposes the
repository layout and module boundaries for implementing `overview.md` and
`workflow.md` — no code exists yet, this is the plan for where it goes.

## Scope

One monorepo. All Go code (server + local agent + shared) lives under one
`core/` directory with a single `go.mod`, sitting at the parent level
alongside the non-Go client projects (VS Code extension, Vue web UI).
Rationale for monorepo over split repos: `overview.md`'s distribution
section already commits to "one source tree, no per-user manual build
step" and a single tag driving the whole release matrix — splitting repos
would fight that. `core/` is named for what unifies everything in it (the
shared Go implementation server and agent both wrap around), not for
either binary specifically — naming it `service` or `agent` would
misleadingly suggest it's only one of the two.

**Update 2026-08-01 — no separate `android/` project.** Capacitor is now
working inside `webui/`, wrapping the same Vue app as a native Android
build instead of a hand-written Kotlin/Compose shell around a `WebView`.
This drops the top-level `android/` directory an earlier draft of this doc
had — `webui/` itself is the Android app now, not a web UI that a separate
native project embeds. See the dedicated section below for what this
changes and what it doesn't.

```
res-remote/
├── core/                        # single Go module: server + agent + shared
│   ├── go.mod
│   ├── cmd/
│   │   ├── res-remote/             # VPS binary — cobra subcommands, see below
│   │   └── res-remote-agent/       # desktop local-agent binary (thin main)
│   ├── pkg/                     # both application stacks + the shared kernel between them — see below
│   │   ├── protocol/               # wire types: catch-up req/resp, submit+dedup token, control msgs
│   │   ├── transport/              # QUIC dial/listen + mTLS setup, shared by server & agent
│   │   ├── compress/               # zstd wrapper (dictionary-ready per overview.md v2 note)
│   │   ├── agent/                   # local-agent core: Start(ctx, cfg) library, no OS-process assumptions
│   │   │   │                         # cfg holds a *list* of servers (host:port + cert bundle each)
│   │   │   ├── model/                 # cached Session transcript, catch-up offset/cursor state
│   │   │   ├── app/                   # business logic: what to do with catch-up bytes, submit
│   │   │   │   │                     # orchestration, history-cache lookups — knows nothing about QUIC
│   │   │   │   └── interfaces.go        # ports: Exchange, LocalHistoryStore
│   │   │   ├── exchange/              # implements the Exchange port — client side of model.md's
│   │   │   │                         # "Exchange protocol": long-poll catch-up loop, dedup-tokened
│   │   │   │                         # submit loop, instant reads, the retry-until-ack mechanism —
│   │   │   │                         # built on pkg/transport, mirrors the server's exchange/
│   │   │   ├── infra/                 # implements app's remaining ports: historystore (local
│   │   │   │                         # session-history cache — format tbd)
│   │   │   ├── errorcode/             # structured error taxonomy — e.g. distinguishing dial failure vs.
│   │   │   │                         # server-side rejection, mirrors the server's errorcode/
│   │   │   ├── locale/                # user-facing strings the agent itself produces (CLI output,
│   │   │   │                         # notifications); English-only today, mirrors the server's locale/
│   │   │   └── routes/                # single localhost HTTP/WS listener, multiplexes all servers by
│   │   │                             # server ID — the agent's local-facing API surface (extension +
│   │   │                             # webui's Capacitor plugin both talk to this one listener)
│   │   └── server/                  # VPS core
│   │       ├── model/                 # entities: Repository, Workspace, Session, Device, AdminToken
│   │       ├── app/                   # use cases: create/delete workspace, submit+dedup, close/open
│   │       │   │                     # session, revoke device, fetch history...
│   │       │   └── interfaces.go        # ports: RegistryStore, GitClient, TmuxDriver, HistoryBackend,
│   │       │                           # PatternSource
│   │       ├── infra/                 # implements app's ports: registry (JSON store), gitops,
│   │       │                         # tmuxbridge, adapters (YAML pattern-table fetcher/cache), historybackend
│   │       │                         # (local/s3 — see model.md's "History storage")
│   │       ├── exchange/              # QUIC message dispatch → app calls — named for model.md's
│   │       │                         # "Exchange protocol" (the long-poll/instant-read/dedup-mutation
│   │       │                         # trio), kept distinct from "routes" which here means an API-style
│   │       │                         # local listener, not this resilient wire protocol
│   │       ├── errorcode/             # structured error taxonomy crossing the wire
│   │       ├── locale/                # user-facing strings; English-only today, seamed for more later
│   │       └── cli/                   # composition root — wires infra impls into app; init / client
│   │                                 # <name> / serve / update subcommand impls
│   └── mobile/
│       └── agentbind/               # gomobile-bind shim wrapping pkg/agent for Android .aar,
│                                    # consumed by a custom Capacitor plugin in webui/android (see below)
├── webui/                       # Vue chat UI — Capacitor project, IS the Android app (see below)
│   ├── capacitor.config.ts
│   ├── src/                        # the Vue app: chat UI, shared by browser dev/preview + Android build
│   └── android/                    # generated by `cap add android`, native Gradle shell Capacitor owns;
│                                   # custom plugin here wraps mobile/agentbind's .aar (open item, see below)
├── extension/                   # VS Code extension (TypeScript)
│   └── src/
│       ├── terminal/               # Pseudoterminal-backed tab
│       ├── treeview/                # repo → clone → session tree (workflow.md hierarchy)
│       ├── git/                     # status bar + git action commands
│       ├── agentLifecycle/          # detect/fetch-on-first-activation/spawn the local agent
│       └── localAgentClient/        # talks to localhost:<port>
├── installer/                   # k3s-style curl|sh install script (OS/arch detect, fetch release, install)
├── .github/workflows/release.yml  # tag-push release matrix (server, 4x agent, gomobile+gradle APK)
└── .claude/architecture/        # this doc + overview.md + workflow.md
```

**No `internal/` in this module — `pkg/agent` and `pkg/server` sit side by
side.** An earlier draft put the server under `internal/server/` on a
reuse argument (only one binary pulls it in, vs. `pkg/agent`'s two
consumers) — dropped 2026-08-01 for consistency: `pkg/agent` can't move
the other direction into `cmd/res-remote-agent/` because `mobile/agentbind`
(a sibling of `cmd/`, not one of its binaries) needs to import it too, so
unifying meant moving `server` to `pkg/` instead. Go's `internal/`
compiler-enforced privacy was never doing real work here anyway — single
module, no external importers — so nothing is lost. `cmd/*` stays strictly
thin main packages either way; `pkg/{agent,server}` are the two
application stacks, `pkg/{protocol,transport,compress}` is the shared
kernel between them.

## Key decision: `pkg/agent` is a library, not a process

The same catch-up/dedup-submit loop has to run in two very different hosts:
a standalone desktop binary the extension spawns/kills, and code embedded
directly inside the Android app's process via `gomobile bind` — overview.md
is explicit that Android gets "identical resilience to the desktop local
agent, not a fallback tier," which only holds if it's the *same* code, not
a second implementation. Switching the app shell from hand-written
Kotlin/Compose to Capacitor (see below) doesn't touch this decision at
all — the Android process still needs the real Go agent embedded in it,
not a reimplementation, whatever wraps it on the outside.

So `pkg/agent` exposes a plain `Start(ctx, cfg) (*Agent, error)` / `Stop()`
library API with no assumption it owns `main()` or a whole OS process.
`cfg` carries the list of configured servers (`overview.md`'s
"Multi-server" section); `Start` fans that out internally into one
catchup/submit loop pair per server and brings up the single multiplexing
`routes` listener — callers never juggle multiple `*Agent` handles for
multiple servers, they still get exactly one. Two thin callers:
- `cmd/res-remote-agent/main.go` — desktop binary, owns its own process
  lifecycle, extension spawns/kills it.
- `mobile/agentbind` — a `gomobile bind`-safe translation shim (gobind only
  supports a restricted type surface: strings, `[]byte`, `error`, single
  method interfaces — no generics, no arbitrary structs across the
  boundary) that calls the exact same `Start`/`Stop`. Logic never lives in
  this package, only marshaling. Consumed from `webui/android/`'s side by
  a small custom Capacitor plugin (Kotlin), not a hand-written Activity/
  Service — see below.

## `webui` is the Android app: Capacitor, not a separate Kotlin/Compose shell

Superseded plan (still reflected in `overview.md`'s Components section,
not yet updated to match): a standalone `android/` directory, a native
Kotlin/Compose app whose foreground service embeds the `.aar` and hosts a
`WebView` pointed at the Vue UI. As of 2026-08-01, Capacitor is working
inside `webui/` instead — the Vue app wraps itself into the Android build
directly (`npx cap add android` generates `webui/android/`, a Gradle
project Capacitor owns and updates via `npx cap sync`), rather than a
hand-rolled native project embedding the web UI as one of several parts.

What this changes:
- **No separate top-level `android/` directory or its own Vue-embedding
  step** — `webui/` is a single project that runs three ways: `vite dev`
  in a browser, `vite build` for whatever static hosting, and `cap sync
  android` + Gradle for the Android APK. One `src/`, not a copy per
  target.
- **Less native code to hand-write** — Capacitor's own Gradle template
  supplies the Activity/manifest/lifecycle plumbing an earlier draft would
  have hand-rolled in Compose.

What this does **not** change:
- **The Go agent still has to be embedded in-process**, per overview.md's
  "full parity, not a reduced tier" decision — Capacitor doesn't relax
  that requirement, it just changes what the native shell around the
  `.aar` looks like. The `.aar` from `mobile/agentbind` gets wrapped by a
  small custom Capacitor plugin living in `webui/android/`, exposing
  `start`/`stop`/message-bridge calls to the Vue side over Capacitor's
  own JS-to-native bridge — filling the same role the hand-written
  foreground service would have, just as a Capacitor plugin module
  instead of bespoke Activity code. **Open item, not yet built or
  verified**: the actual plugin wiring (does the `.aar`'s lifecycle fit
  cleanly inside a Capacitor plugin's lifecycle, does it need its own
  foreground service the plugin merely starts/binds to for
  survive-backgrounding reasons, etc.) — flagging this explicitly rather
  than asserting it's solved.
- **The localhost contract is unchanged** — the plugin still talks to the
  embedded agent's `routes` listener exactly like the desktop extension
  talks to its local agent process; `webui`'s own app code (`src/`)
  doesn't know or care that it's talking to an in-process plugin bridge
  on Android vs. `localhost:<port>` in a browser/dev context, provided the
  plugin's bridge is shaped as the same interface.

## Why one Go module, not three

`pkg/protocol` and `pkg/transport` are shared verbatim by the server and
the agent. A framing/version drift between them is exactly the failure
mode overview.md's "protocol-version check at handshake" open item is
worried about — one module guarantees both sides compile against the
identical types on every build; separate modules would need version
pinning that could skew silently.

## `cmd/res-remote` subcommands

`workflow.md` describes three invocations of what's clearly one binary —
structured as one Cobra root command (`github.com/spf13/cobra`, added
2026-08-01; skeleton wired in `pkg/server/cli`, subcommand bodies
still stubs pending the registry/transport/CA work they depend on). Bare
invocation runs the same `RunE` as `serve`, matching `workflow.md`'s
"or bare invocation, as the systemd `ExecStart`" note.
- `res-remote init` — generate CA, issue server cert, write config,
  install systemd unit, print the standing admin token.
- `res-remote client <name>` — generate a named device's cert bundle.
- `res-remote serve` (or bare invocation, as the systemd `ExecStart`) —
  run the actual QUIC listener / registry / tmux bridge / git endpoints.
- `res-remote update` (added 2026-08-01) — self-update the server binary:
  check GitHub Releases for a newer tag, download the matching
  linux/amd64|arm64 asset, atomically replace the running binary, restart
  via systemd. Manually triggered (SSH in, run it) — not a systemd timer —
  so the server never restarts itself mid-session on its own schedule.

## Open questions this raises

- **Wire encoding for `pkg/protocol`** — plain Go `encoding/gob` or JSON
  (no codegen, fine since every client is Go or Go-via-gomobile today) vs.
  Protobuf (codegen overhead, but hands the WebView's Vue layer a typed
  schema for free if it ever needs to read wire format directly instead of
  going through the agent's local HTTP/WS). Leaning gob/JSON for v1 — no
  non-Go client is planned yet.
- ~~Adapter pattern tables as Go code vs. data files~~ **Resolved
  2026-08-01:** YAML data files, fetched live from GitHub by the server
  and cached to disk (`/var/lib/res-remote/adapters/` or similar), with a
  copy embedded in the binary as the fallback default so a fresh or
  offline install still detects prompts before the first successful
  fetch. Motivation: Claude Code's prompt format drifts independently of
  the server's own release cadence, and this way that drift is fixed by
  editing a YAML file in the repo, not a server rebuild+redeploy.
  Deliberately **not** extended to git/tmux command invocation
  (`gitops`/`tmuxbridge`) — those are stable primitives with no comparable
  need to change out-of-band, so fetching+executing scripts for them would
  add real attack surface (arbitrary code execution vs. inert pattern
  data) for no corresponding benefit. They stay compiled Go, updated the
  normal way via `res-remote update` above.
- ~~CLI framework choice for `cmd/res-remote`'s subcommands~~ **Resolved:**
  Cobra.
- **CI scope for `extension/` (npm) and `webui/android` (gradle, via
  Capacitor)** — own lint/test jobs on every push, or build-only-on-tag
  like the Go release matrix.
- **The Capacitor plugin's exact shape** — new open item from the
  `android/` → `webui/android` switch above: how `mobile/agentbind`'s
  `.aar` actually plugs into a Capacitor plugin class, and whether the
  embedded agent needs its own foreground service for
  survives-backgrounding behavior that the plugin merely starts/binds to.
  Not yet built or verified, just assumed workable.
- Still carries forward everything unresolved in `overview.md` and
  `workflow.md` (QUIC framing detail, retry/backoff tuning, Vue vs.
  alternatives for the mobile UI, etc.) — this doc only adds the
  filesystem/module shape, doesn't resolve those.
