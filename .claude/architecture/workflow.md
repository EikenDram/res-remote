# ResRemote — typical workflow

Status: design sketch, draft. Last revised 2026-08-01. Builds on the
architecture in `overview.md` — read that first for the topology and
resilience model this walks through.

## Scope

Two phases, very different in frequency:

1. **Bootstrap** — done once per deployment (once ever, if it's just your
   VPS; once per new user, if others end up running this).
2. **Everyday session start** — done every time you sit down to work.

## Phase 1: Bootstrap

### Precondition

A VPS with git, tmux, `claude` (Claude Code CLI), and a git remote (e.g.
Gitea) already installed and running. **res-remote does not provision any
of this** — it only adds itself on top of a box that's already set up. This
is a deliberate scope cut: res-remote is "one more binary," not a server
provisioning system.

### VPS side

1. **Install script** — k3s-style (`curl -sfL https://get.res-remote.dev |
   sh -` or similar): detects OS/arch, downloads the matching binary from
   the latest GitHub Release, installs it (e.g. `/usr/local/bin/res-remote`).
   Safe to re-run for upgrades — same idempotent-script precedent k3s uses.
2. **`res-remote init`** (one-time) — generates the private CA, issues the
   server's own cert off it, writes config (listen port, session-registry
   storage path), installs + enables a systemd unit so the server survives
   reboots/crashes without a manual restart. Also generates a **standing
   admin token** — same idea as k3s's `node-token` file: a long-lived
   credential, not single-use or short-TTL, that can enroll any number of
   devices over the life of the deployment. `cat` it whenever a new device
   needs it; regenerating/rotating it is a separate, deliberate action, not
   something that happens automatically.
3. **Open the QUIC port** in the VPS firewall — ufw/iptables/cloud security
   group, whatever the box uses. Not something res-remote manages itself.
4. **`res-remote client <name>`** (run over SSH, on the VPS, whenever a
   direct-copy cert is wanted) — generates a cert bundle (private key +
   signed cert) for a named device, independent of the admin token above.
   This is the "cert provisioning tooling" open item from overview.md, now
   with an actual shape: a subcommand, not manual `openssl`.

### Dev machine side

5. **Install the VS Code extension** — it fetches the matching local-agent
   binary from the same GitHub Release mechanism. Resolves overview.md's
   "bundle vs. fetch" open question in favor of fetch.
6. **Add-a-server wizard** — on activation, the extension checks whether
   the local agent already has a config (`~/.res-remote/config.toml` or
   platform equivalent — deliberately the agent's own config file, not VS
   Code `settings.json`, since the same agent binary/logic also runs
   embedded on Android, which has no `settings.json` to read), and whether
   that config's servers list is empty. If so, it walks through setup for
   one server. This is **not a one-time-ever step**: per overview.md's
   "Multi-server" section, the same wizard is reachable any time afterward
   via a **"+ Add Server"** command (also offered inline from the "+ New
   Clone" flow's server picker, step 2 below) to enroll a second, third,
   etc. server — each addition is machine-wide, not per-workspace, so once
   a server is added every repo you open can see it, no re-prompting per
   project.
   - **Prompt 1: server address** (host:port) and a short display name
     (overview.md's open item on per-server labeling — needed once more
     than one server exists).
   - **Prompt 2: which credential path** — the wizard surfaces the choice
     from step 4/6 directly as two options:
     - **Paste admin token** → agent generates its own keypair locally and
       submits a CSR authenticated by the token, retrying until it lands
       (same idempotent pattern as the rest of the resilience model, so a
       bad connection just means a slower first setup, not a failure).
     - **Browse to cert files** → point at the private key + cert already
       copied over from `res-remote client <name>` on the VPS.
   - Either way, the result gets appended as a new entry in the agent
     config's servers list — each server keeps its own cert bundle,
     per overview.md's Authentication section, since each VPS is its own
     private CA.
7. **First connect** — mTLS handshake test against the newly added server,
   confirms steps 1-6 actually worked before anyone tries to open a real
   session on it.

### First project

8. **Point the VPS at a project** — either an existing Gitea repo or a path
   to clone. This is where the first tmux session + tool adapter actually
   gets created.

## Distribution

- **GitHub Actions builds a release matrix on tag push**: `linux/amd64` +
  `linux/arm64` for the VPS server binary, `linux/amd64` + `darwin/amd64` +
  `darwin/arm64` + `windows/amd64` for the local agent, and a `gomobile
  bind` + Gradle assembly for the Android APK — all attached to one GitHub
  Release. One source tree, no per-user manual build step.
- **The install script is generic**, not bespoke to any one VPS — same
  script works whether it's fetching for your box or someone else's, same
  pattern tools like k3s/`eget`/ripgrep use for exactly this reason.
- **Open: protocol-version check at handshake.** With independent
  deployments each auto-fetching "latest" on their own schedule, server and
  agent are no longer guaranteed to be in lockstep the way a single-user
  single-VPS setup implicitly was. Handshake should assert a compatible
  version and fail loud on mismatch rather than silently misbehaving.

## Phase 2: Everyday session start

1. **Open VS Code** → extension activates → spawns the local agent if not
   already running (config already present from the Phase 1 wizard, so no
   prompting).
2. **Repo/clone panel** (sidebar `TreeView`, already sketched as a
   component in overview.md) — the real hierarchy is repo → clone →
   session, not a flat list of sessions. A clone now carries **which
   configured server it lives on** as part of its identity (label shown
   as e.g. `feature-x @ home-server`), rather than the tree gaining a
   whole separate top-level layer for servers — a repo's clones can be
   spread across more than one server, and this keeps "repo" as the one
   thing you're actually looking for day to day:
   - **Top level: repos**, identified by remote URL. Auto-matched against
     whatever the currently-open VS Code workspace's own git remote is, so
     a repo you already have open locally doesn't need a manual "register
     this project" step.
   - **Under each repo: clones, each pinned to one configured server.** A
     clone is a `git worktree` on that server, deliberately not a full
     separate `git clone` — worktrees share the one object store, so N
     parallel checkouts of the same repo *on the same server* cost the
     disk of their working files only, not the full history N times over
     (matters given the limited-VPS discussion earlier; doesn't apply
     across servers, which never share storage). Each clone has its own
     branch and its own working directory.
   - **Under each clone: at most one tmux session**, running the tool
     adapter. This is what "two sessions on the same repo" actually means
     now — two separate worktrees on two branches (possibly on two
     different servers), never two processes sharing one directory (the
     same-directory race concern from earlier stays solved, just one
     level down from where it was before).
   - **Click a clone's session** → attach. Terminal tab opens, backed by
     the offset-catch-up stream (tagged with that clone's server ID, per
     overview.md's Multi-server section) resuming from wherever the
     buffer left off.
   - **"+ New Clone"** → pick a **server** (from the configured list, or
     inline **"+ Add Server"** triggering the Phase-1 wizard for just that
     one server), a branch (existing or new), and a **tool adapter** (just
     Claude Code as an option for now; overview.md already treats this as
     swappable, so more entries here later is "add a pattern table," not
     a redesign). Creates the worktree on the chosen server, starts a
     tmux session running the chosen tool in it.
   - **The tool choice is saved as part of the clone's registry entry**,
     durably (disk, not just in-memory, on whichever server the clone is
     on) — this is what makes reopening a repo "just work" without
     re-prompting: if that server ever restarts and tmux comes back
     empty, it knows, per clone, which tool to relaunch automatically
     rather than asking again. This also settles overview.md's open
     question on session-registry persistence in favor of "persists to
     disk," specifically for this reason.
   - **Delete/stop on a clone** → tears down its tmux session and removes
     the worktree on that clone's server, freeing both that server's disk
     and the concurrency-cap slot (Phase 1 VPS-side discussion) it was
     holding — never touches any other configured server.
3. **Local git clone** (on the dev machine, separate from the VPS-side
   worktrees above) already sitting there for parallel edits; git action
   buttons hit the VPS git endpoints.

Superseded from an earlier draft: auto-attaching to a project's session
based on which folder happens to be open. The panel replaces that guess
with an explicit tree — attaching, creating, and stopping are all the same
one deliberate click either way, so there's no separate "unambiguous vs.
ambiguous" case to design around. (A nice-to-have on top, not required:
auto-expanding/highlighting the repo that matches the currently-open
workspace.)

## Open questions carried over

- Whether Gitea's own setup is a res-remote precondition (as written here)
  or worth a "not what this covers" callout — leaning toward leaving it a
  precondition, matching overview.md treating it as just-another-remote.
- Concurrency cap enforcement — what happens when "+ New Session" is
  clicked past whatever cap a given VPS is configured with (error? prompt
  to stop an existing one first?). Now per-server rather than global, but
  otherwise unchanged by multi-server.
- Same repo cloned on two different configured servers at once — any need
  to warn or dedupe, or just treat it like today's same-repo-two-branches
  case (two independent clones, no special handling)? Leaning toward the
  latter — nothing about a second server makes the two clones any more
  coupled than two branches on one server already are.
- Removing a server from the config — what happens to its clones/sessions
  in the tree (just disappear since the agent stops connecting? explicit
  "forget server" step that also warns about orphaned VPS-side state it
  can no longer reach)? Not addressed yet.
- Everything still open in `overview.md` (QUIC framing, tool-adapter
  pattern-table format, session registry persistence, etc.) — unaffected by
  this document.
