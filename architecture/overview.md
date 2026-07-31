# ResRemote — architecture overview

Status: design sketch, no implementation yet. Last revised 2026-07-31.

## Goals

Replace the current mosh + tmux + Termius workflow with something that keeps
mosh's resilience to a genuinely bad connection (low bandwidth, high latency,
multi-minute blackouts) while giving VS Code-quality rendering, quick git
actions, and usable session organization — see the pain points in the root
`README.md`.

## Topology

```mermaid
flowchart TB
  subgraph DEVHOST["dev machine · poor connection"]
    VSX["VS Code extension"]
    AGENT["local agent (Go)"]
    CLONE["local git clone"]
    VSX -->|localhost, plain WS/HTTP| AGENT
  end

  subgraph MOBILE["Android"]
    APK["Android app · embedded Go agent + WebView"]
  end

  subgraph VPS["VPS · Debian, portable to home box / WSL2"]
    subgraph GO["Go server"]
      REG["session registry"]
      BRIDGE["tmux bridge"]
      ADAPT["tool adapters"]
      GITOPS["git endpoints"]
    end
    subgraph SESS["tmux sessions"]
      S1["claude · project A"]
      S2["other CLI · project B"]
    end
    GITEA["Gitea"]
  end

  AGENT -->|offset catch-up + dedup submit, mTLS over QUIC| GO
  APK -->|offset catch-up + dedup submit, mTLS over QUIC| GO
  BRIDGE -->|send-keys / pipe-pane| SESS
  ADAPT -.-> BRIDGE
  REG -.-> SESS
  GITOPS -->|commit / push / pull / rebase, localhost| GITEA
  CLONE -->|pull, fast-forward only| GITEA
```

**Legend:** amber-class components (`ADAPT`, session nodes) are the
per-CLI-tool-swappable path; teal-class components (`GITEA`, `GITOPS`,
`CLONE`) are the always-local-to-the-VPS git path.

## Transport & resilience — the important part

The requirement: survive not just flaky Wi-Fi, but **full blackouts up to
~10 minutes**, both low bandwidth and high latency. This rules out a plain
WebSocket (or any raw TCP connection) as the dev-machine ↔ VPS transport —
TCP has no good way to distinguish "silent but alive" from "dead," and
re-establishing a TCP+TLS session from scratch after every drop is both slow
and loses in-flight state.

**Decision: a local agent process on the dev machine owns the only
connection that leaves the machine.**

- **VS Code extension ↔ local agent**: localhost/loopback. Plain WebSocket
  or HTTP is fine here — this hop is never actually unreliable, so it needs
  none of the resilience machinery. The extension is a thin client; it
  always talks to `localhost:<port>` and doesn't know or care what's
  happening on the WAN side.
- **Local agent ↔ VPS Go server**: **QUIC**, not WebSocket/TCP — but QUIC is
  the efficiency layer here, not the load-bearing resilience guarantee. See
  "Resilience model" below for what actually is.
  - **Connection migration** — survives the client's IP/network changing
    (e.g. wifi → cellular, or a proxy exit swap) without tearing down the
    session, so most real-world disruption never even needs a retry.
  - **Independent multiplexed streams** — the terminal-output stream and
    a git-proxy request/response stream share one connection without
    head-of-line-blocking each other, unlike stacking multiple logical
    channels on one TCP connection.
  - **Cheaper reconnection** than a fresh TCP+TLS handshake when a full
    reconnect is unavoidable.
  - Go has a mature library for this (`quic-go`), fitting the server's
    existing language choice.
  - **Explicitly validated against proxy swaps**: dev machine routes through
    a TUN-mode proxy (happ). Even though TUN makes address changes
    invisible to the local app itself, the VPS still observes a different
    source IP whenever the proxy's upstream exit changes — QUIC identifies
    connections by Connection ID rather than IP:port, so this is the same
    migration path as a wifi/cellular handoff, not a special case needing
    extra design.

### Resilience model — idempotent retry, not connection survival

The actual guarantee doesn't come from any connection staying alive — no
transport can promise that through a true multi-minute blackout, since a
silent-but-alive link is indistinguishable from a dead one without *some*
timeout. It comes from making every unit of communication a small,
stateless, idempotent, retryable request/response, so "keep retrying until
one gets through" is sufficient on its own, with no session state that can
be lost in between. (This is the pattern the user validated by hand with an
earlier prototype: a plain HTTP GET snapshotting `tmux capture-pane`,
retried until one landed. Same idea, fixed to not lose data between polls.)

- **Output — one mechanism, not two.** No separate "live push while
  healthy, fall back to polling when not" — that's two code paths to
  maintain for a smoothness benefit that isn't wanted here. Instead the
  catch-up request ("everything since offset N") is **long-polling**: the
  VPS holds the request open until either new data exists or a timeout
  elapses, then responds. Same exact request shape whether the connection
  is perfectly healthy or actively failing — a healthy connection just
  gets a fast response because the server answers the moment it has
  something; a failing one times out or errors and the agent retries the
  *identical* request. No branching, no distinct "modes," no double
  implementation. It's the fix over the GET-a-snapshot prototype either
  way: a late-succeeding request returns the full gap, not just the latest
  screen.
- **Input — submit with a dedup token.** Each composed message carries a
  client-generated ID. The local agent retries submission until
  acknowledged; the VPS server tracks which IDs it's already applied, so a
  retry after an ambiguous failure (sent, but ack lost) never double-submits
  a prompt. Already a single mechanism, unaffected by the collapse above.
- **QUIC's role, unchanged in kind, just carrying one request type now
  instead of two:** fewer full reconnects needed (migration), independent
  streams so one slow catch-up doesn't block a git-proxy call, faster
  handshake when a reconnect does happen. It's still purely an efficiency
  layer under the single retry mechanism, not a second mechanism.

**Compression (needed — dev-machine link measured as low as ~0.2 KB/s):**
payloads are zstd-compressed before being written to the QUIC stream, on
both directions (terminal output VPS→dev, composed input dev→VPS). At this
bandwidth CPU is essentially free relative to the bottleneck, so it's worth
spending cycles on ratio — zstd gives ratios competitive with much slower
algorithms (xz/lzma) while keeping fast decompression and good streaming
support (`klauspost/compress/zstd` in Go). A pre-trained dictionary (built
from real session transcripts, once some exist) would meaningfully help
small chunks, which don't have much internal redundancy on their own — v2
refinement, not a v1 blocker. **Do not** recompress git-proxy traffic (pack
objects are already zlib-compressed — near-zero gain, sometimes negative)
— scope compression to the terminal I/O stream. **Security note:** QUIC/TLS
deliberately don't compress (removed industry-wide post CRIME/BREACH, where
compressing secrets alongside attacker-influenceable content let attackers
infer the secret from ciphertext-length changes) — keep auth
tokens/credentials out of any compressed stream/context shared with
arbitrary user-writable content, as a matter of hygiene even though the
realistic risk here (single-user tool, no untrusted browser origin) is low.
The resumable buffer below can store history compressed too, cutting its
footprint since decompression is cheap enough not to slow down replay.

**Buffer implementation:** the VPS Go server captures tmux pane output into
a durable, append-only, offset-addressable buffer per session — this is
what the catch-up requests in the resilience model above actually read
from. Sized/retained generously enough to cover a full ~10-minute blackout
of active Claude output, not just idle gaps.

**Input composition** stays entirely client-side (in the extension's input
box) — nothing is sent mid-typing over either hop, so typing latency is
structurally not exposed to the network. Submission itself follows the
dedup-token retry pattern above.

**Android gets full parity with desktop, not a reduced tier.** Superseded
an earlier PWA-based plan that would have been stuck on plain HTTP/WS,
best-effort only, since browsers can't do raw QUIC/UDP without
`WebTransport` (not mature enough to depend on — still worth revisiting
later, not committing to now). Instead, the same Go agent — including the
QUIC client and the offset-catch-up/dedup-submit loop — runs natively
inside the Android app via `gomobile bind` (see Components below), so
Android gets identical resilience to the desktop local agent, not a
fallback tier.

## Authentication — mutual TLS, folded into the QUIC handshake

The VPS server is reachable from the open internet (dev machine and Android
both connect over WAN), so it needs real auth, not just encryption — QUIC
already mandates TLS 1.3 for the channel, but that alone doesn't say *who*
is allowed to connect.

**Decision: mTLS, not a bearer token/API key per request.** A small private
CA (self-signed, user-controlled, nothing public) issues one client
certificate per trusted device — dev-machine local agent, Android app's
embedded agent. The VPS QUIC listener requires a client cert and rejects
any connection not signed by that CA. The client side pins the VPS's own
server certificate directly (no public CA like Let's Encrypt needed for
that either). Both directions authenticate in the same handshake QUIC
already has to do — genuinely mutual TLS, not just server-auth TLS.

**Why this, specifically because of the tiny-exchanges requirement:** the
auth cost is paid once per QUIC connection establishment, not once per
message. Because connection migration keeps that same authenticated
connection alive across roaming/proxy-swaps/brief drops, the handshake
(and its auth cost) is only repeated on a true full reconnect — not on
every small catch-up or submit call riding the connection. A bearer-token
scheme would instead add overhead to *every single request forever*, the
opposite of what's wanted at ~0.2 KB/s. mTLS is also strictly stronger
security-wise — proof-of-possession of a private key, never a secret
transmitted or logged anywhere, versus a token that fully impersonates the
client if it ever leaks.

**Out of scope for this mechanism:** the localhost hops (extension ↔ local
agent, WebView ↔ embedded agent) never touch the network, so they don't
need certs — just bind those listeners strictly to `127.0.0.1`, not
`0.0.0.0`, so nothing else on the machine/LAN can reach them either.

**Known cost:** one-time manual provisioning per device (generate the cert,
install it into the local agent's config / bake it into the Android build)
— not recurring, just setup overhead when adding a new device.

## Components

### Client side
- **VS Code extension (TypeScript)** — `Pseudoterminal`-backed terminal tab
  (reuses VS Code's own xterm.js-based renderer, native scrollback/
  copy-paste), sidebar `TreeView` for session list, `showInformationMessage`
  action buttons for special TUI prompts, commands + status bar for git
  actions. Talks only to the local agent, never the VPS directly.
- **Local agent (Go)** — the only process that actually crosses the WAN.
  Owns the QUIC session to the VPS, runs the offset-catch-up/dedup-submit
  retry loop, and exposes a trivial localhost interface to the extension.
  Bundled with and managed by the VS Code extension — installing the
  extension installs/runs the agent, no separate manual step. Still a
  genuinely separate native process (extension host is Node/Electron; agent
  is a static Go binary), just installed and lifecycle-managed together.
  Doesn't need to survive VS Code being fully closed — the durable buffer
  lives on the VPS, not locally, so the agent only needs to be present
  *when you want to talk to the VPS*, not running 24/7. Extension spawns it
  detached on activation if not already running.
- **Android app** — thin native Kotlin shell (Jetpack Compose) running a
  foreground service that embeds the Go agent, compiled to an `.aar` via
  `gomobile bind`. Same relationship as the desktop side: a `WebView`
  hosts a Vue chat UI (message-bubble view, not raw terminal — see UI
  notes below) that talks to the embedded agent's local HTTP/WS listener
  exactly like the VS Code extension talks to its local agent — one app
  process instead of two, same shape otherwise. Gets full QUIC-based
  resilience parity with desktop, not the best-effort tier a plain PWA
  would've had. Sideloaded (installed directly from a built APK), no Play
  Store distribution needed for personal use.
- **Local git clone** — real folder open in VS Code; native file tree,
  diffs, merge-conflict UI come for free. Not read-only — user does
  parallel local edits. Auto-pull only fires as a clean fast-forward; if it
  can't, it just notifies rather than merging/rebasing/discarding anything
  automatically. Merge conflicts are resolved manually by the user.

### VPS side
- **Session registry** — tracks active tmux sessions: project, status,
  which tool adapter applies.
- **tmux bridge** — drives tmux via `send-keys`/`pipe-pane` rather than
  owning a pty directly, so a manual `tmux attach` always still works as a
  debugging/manual-fallback path.
- **Tool adapters** — per-CLI-tool prompt-pattern table (for recognizing
  permission/trust/plan-approval prompts and turning them into buttons) +
  launch command. Claude Code today; the bridge/registry/transport layers
  are already agnostic to which CLI tool runs in the pane, so a second tool
  is "write a new pattern table," not a redesign. Holds for tools sharing
  the current CLI-coding-agent paradigm (persistent TUI, compose+submit,
  box-drawn permission prompts) — not guaranteed for a fundamentally
  different interaction model.
- **Git endpoints** — commit/push/pull/rebase against whatever remote the
  project is configured with (GitHub, a self-hosted Gitea, anything) — not
  hardcoded to Gitea. When the remote happens to be colocated on the same
  VPS (e.g. a local Gitea instance), those calls are localhost-speed with
  zero bandwidth cost; against an external remote like GitHub they instead
  ride the VPS's own connection, which — unlike the dev machine's — is
  solid, so it's still never the bottleneck in practice, just not literally
  same-machine.
- **Gitea** — the actual git remote/origin.

## Open questions

- Exact QUIC session/stream framing for multiplexing terminal output vs.
  git-proxy calls vs. control messages.
- Tool-adapter pattern-table format (regex list? small DSL?).
- ~~Session registry persistence — survives a Go server restart, or rebuilt
  from live tmux state on boot?~~ **Resolved in `workflow.md`:** persists to
  disk, not rebuilt from live tmux state — each clone's registry entry
  durably records which tool adapter it's running, so a VPS restart (tmux
  coming back empty) can relaunch the right tool automatically instead of
  re-prompting.
- Whether git-proxy calls should ride the same QUIC connection as the
  terminal stream (probably yes, for one resilient tunnel) or stay as
  separate simple HTTPS calls to Gitea when the connection happens to be up.
- `WebTransport` for a generic no-install browser fallback client (a device
  other than the dev machine or the Android app) — revisit once browser
  support is solid, not a current dependency. Not needed for Android
  itself anymore, since that gets full native parity.
- Cert provisioning tooling — a small script/command to generate the
  private CA once and issue a new device cert, so adding a device is a
  one-liner rather than manual `openssl` incantations each time.
- Retry/backoff tuning for the catch-up and submit loops — interval,
  backoff curve, and what "still trying" vs. "given up, tell the user"
  looks like in the UI.
- Agent distribution: bundle all per-platform Go binaries in the VSIX
  directly, or fetch the right one from a **GitHub Release** on first
  activation (keeps the extension package small) — res-remote's own repo
  lives on GitHub, not Gitea; Gitea is only relevant as the git remote for
  *projects Claude edits via the tool*, a separate concern. Either way,
  keep extension/agent versions in lockstep so they never drift out of
  protocol sync.
- Frontend framework for the mobile UI — Vue is the current lean (user
  already knows it, avoids stacking a new frontend framework on top of the
  genuinely new Android/gomobile territory) but nothing is built yet, so
  this is still open, not committed.
