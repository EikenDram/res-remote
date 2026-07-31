# ResRemote — code structure

Status: design sketch, draft. Last revised 2026-08-01. Proposes the
repository layout and module boundaries for implementing `overview.md` and
`workflow.md` — no code exists yet, this is the plan for where it goes.

## Scope

One monorepo. All Go code (server + local agent + shared) lives under one
`core/` directory with a single `go.mod`, sitting at the parent level
alongside the non-Go client projects (VS Code extension, Android app, Vue
web UI). Rationale for monorepo over split repos: `overview.md`'s
distribution section already commits to "one source tree, no per-user
manual build step" and a single tag driving the whole release matrix —
splitting repos would fight that. `core/` is named for what unifies
everything in it (the shared Go implementation server and agent both wrap
around), not for either binary specifically — naming it `service` or
`agent` would misleadingly suggest it's only one of the two.

```
res-remote/
├── core/                        # single Go module: server + agent + shared
│   ├── go.mod
│   ├── cmd/
│   │   ├── res-remote/             # VPS binary — cobra subcommands, see below
│   │   └── res-remote-agent/       # desktop local-agent binary (thin main)
│   ├── pkg/                     # reused across cmd/* and mobile/
│   │   ├── protocol/               # wire types: catch-up req/resp, submit+dedup token, control msgs
│   │   ├── transport/              # QUIC dial/listen + mTLS setup, shared by server & agent
│   │   ├── compress/               # zstd wrapper (dictionary-ready per overview.md v2 note)
│   │   └── agent/                  # local-agent core: Start(ctx, cfg) library, no OS-process assumptions
│   │       ├── catchup/              # offset catch-up long-poll loop
│   │       ├── submit/               # dedup-token submit loop
│   │       └── localsrv/             # localhost HTTP/WS listener (extension + Android WebView talk to this)
│   ├── internal/                 # private to one binary, not reused elsewhere
│   │   └── server/                  # VPS core
│   │       ├── registry/              # session registry, disk-persisted (workflow.md decision)
│   │       ├── tmuxbridge/            # send-keys / pipe-pane driver
│   │       ├── adapters/              # per-tool pattern tables + launch cmd (claude.go, ...)
│   │       ├── gitops/                # commit/push/pull/rebase endpoints
│   │       └── cli/                   # init / client <name> / serve subcommand impls
│   └── mobile/
│       └── agentbind/               # gomobile-bind shim wrapping pkg/agent for Android .aar
├── android/                     # Kotlin/Compose app, foreground service embeds the .aar + WebView
├── webui/                       # Vue chat UI (still "leaning," per overview.md open Qs) → bundled into android assets
├── extension/                   # VS Code extension (TypeScript)
│   └── src/
│       ├── terminal/               # Pseudoterminal-backed tab
│       ├── treeview/                # repo → clone → session tree (workflow.md hierarchy)
│       ├── git/                     # status bar + git action commands
│       ├── agentLifecycle/          # detect/fetch-on-first-activation/spawn the local agent
│       └── localAgentClient/        # talks to localhost:<port>
├── installer/                   # k3s-style curl|sh install script (OS/arch detect, fetch release, install)
├── .github/workflows/release.yml  # tag-push release matrix (server, 4x agent, gomobile+gradle APK)
└── architecture/                # this doc + overview.md + workflow.md
```

**`pkg/` vs `internal/server/`:** the dividing line is reuse, not
visibility (both sit under the same module, so Go's `internal/` access
rule doesn't actually separate them here) — `pkg/` holds anything imported
by more than one entrypoint (both `cmd/*` binaries, or `mobile/agentbind`);
`internal/server/` holds wiring that's only ever pulled into the one VPS
binary.

## Key decision: `pkg/agent` is a library, not a process

The same catch-up/dedup-submit loop has to run in two very different hosts:
a standalone desktop binary the extension spawns/kills, and code embedded
directly inside the Android app's process via `gomobile bind` — overview.md
is explicit that Android gets "identical resilience to the desktop local
agent, not a fallback tier," which only holds if it's the *same* code, not
a second implementation.

So `pkg/agent` exposes a plain `Start(ctx, cfg) (*Agent, error)` / `Stop()`
library API with no assumption it owns `main()` or a whole OS process. Two
thin callers:
- `cmd/res-remote-agent/main.go` — desktop binary, owns its own process
  lifecycle, extension spawns/kills it.
- `mobile/agentbind` — a `gomobile bind`-safe translation shim (gobind only
  supports a restricted type surface: strings, `[]byte`, `error`, single
  method interfaces — no generics, no arbitrary structs across the
  boundary) that calls the exact same `Start`/`Stop`. Logic never lives in
  this package, only marshaling.

## Why one Go module, not three

`pkg/protocol` and `pkg/transport` are shared verbatim by the server and
the agent. A framing/version drift between them is exactly the failure
mode overview.md's "protocol-version check at handshake" open item is
worried about — one module guarantees both sides compile against the
identical types on every build; separate modules would need version
pinning that could skew silently.

## `cmd/res-remote` subcommands

`workflow.md` describes three invocations of what's clearly one binary —
structured as one Cobra (or similar) root command:
- `res-remote init` — generate CA, issue server cert, write config,
  install systemd unit, print the standing admin token.
- `res-remote client <name>` — generate a named device's cert bundle.
- `res-remote serve` (or bare invocation, as the systemd `ExecStart`) —
  run the actual QUIC listener / registry / tmux bridge / git endpoints.

## Open questions this raises

- **Wire encoding for `pkg/protocol`** — plain Go `encoding/gob` or JSON
  (no codegen, fine since every client is Go or Go-via-gomobile today) vs.
  Protobuf (codegen overhead, but hands the WebView's Vue layer a typed
  schema for free if it ever needs to read wire format directly instead of
  going through the agent's local HTTP/WS). Leaning gob/JSON for v1 — no
  non-Go client is planned yet.
- **Adapter pattern tables as Go code vs. data files** —
  `internal/server/adapters/<tool>.go` keeps "add a tool" literally meaning
  "add a file" (matches how overview.md already frames it), vs. YAML/regex
  data files that would let pattern tables be edited without a rebuild.
  Leaning Go code for v1; nothing in the docs asks for runtime-editable
  adapters.
- **CLI framework choice** for `cmd/res-remote`'s subcommands (Cobra is
  the default assumption above, not yet decided).
- **CI scope for `extension/` (npm) and `android/` (gradle)** — own
  lint/test jobs on every push, or build-only-on-tag like the Go release
  matrix.
- Still carries forward everything unresolved in `overview.md` and
  `workflow.md` (QUIC framing detail, retry/backoff tuning, Vue vs.
  alternatives for the mobile UI, etc.) — this doc only adds the
  filesystem/module shape, doesn't resolve those.
