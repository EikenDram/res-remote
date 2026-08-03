# Plan: Agent Server Exchange + Routes

## Context

The server exchange is complete (protocol, transport, app, exchange handler all
done). The agent packages under `pkg/agent/` are empty stubs — every file is
just a `package X` declaration.

This plan covers:
1. The agent-side QUIC exchange layer: dialing the server, catch-up long-poll
   loop, submit/key retry loop, and one-shot calls.
2. The agent config (servers list + lockfile).
3. `pkg/agent/agent.go` — `Start`/`Stop` library entry point.
4. `pkg/agent/routes` — the localhost HTTP + WS listener the extension talks to.

Not in scope: agent app logic, mobile binding, the extension itself.

The current server accepts **one stream per QUIC connection** — each call dials
fresh, sends one `ClientMsg`, reads response(s), and the connection closes. The
exchange layer is designed around this.

---

## Package layout

```
pkg/agent/
  model/model.go              — ServerConfig, AgentConfig
  serverconn/conn.go          — dial + stream open/close + JSON helpers  (new package)
  exchange/
    instantread/instantread.go — one-shot req+response (reads + mutations)
    submit/submit.go           — dedup-token retry loop (MsgSubmit, MsgKey)
    catchup/catchup.go         — long-poll streaming loop (MsgCatchUp)
  routes/routes.go            — localhost HTTP + WS mux
agent.go                      — Start(ctx, cfg) / Stop()
```

The existing `exchange/instantread` stub is repurposed to cover all one-shot
calls (reads and mutations alike — they're the same wire shape). No new `call`
package needed.

---

## What changes

### 1. Agent model — `pkg/agent/model/model.go`

```go
type ServerConfig struct {
    Name     string // short display name, user-chosen
    Addr     string // host:port
    CertFile string
    KeyFile  string
    CAFile   string
}
```

Just the per-server connection config. Offset/history state lives in `app`
(out of scope).

### 2. Server connection helper — `pkg/agent/serverconn/conn.go`

New file in a new package. Two exported functions:

```go
// OpenStream dials a fresh QUIC connection and opens one stream, sending req.
// Caller must close both stream and conn when done.
func OpenStream(ctx context.Context, cfg model.ServerConfig, req protocol.ClientMsg) (quic.Stream, *quic.Conn, error)

// ReadOne reads a single newline-terminated JSON ServerMsg from stream.
func ReadOne(stream quic.Stream) (protocol.ServerMsg, error)
```

`OpenStream` internally calls `transport.Dial`, opens a `quic.Stream` via
`conn.OpenStreamSync(ctx)`, marshals `req` to JSON + `\n`, writes it, returns
stream + conn. `ReadOne` does `json.NewDecoder(stream).Decode(&msg)`.

### 3. One-shot calls — `pkg/agent/exchange/instantread/instantread.go`

```go
// Do sends one request and reads one response. Used for instant reads
// (MsgListRepos, MsgListWorkspaces, etc.) and mutations (MsgCreateWorkspace,
// MsgGitCommit, etc.) where no retry logic is wanted at this layer.
func Do(ctx context.Context, cfg model.ServerConfig, req protocol.ClientMsg) (protocol.ServerMsg, error)
```

Implementation:
1. `serverconn.OpenStream(ctx, cfg, req)` → stream, conn
2. `defer conn.CloseWithError(0, "")`
3. `defer stream.Close()`
4. `serverconn.ReadOne(stream)` → return resp, err

If `resp.Error != ""`, return the msg but also wrap it as a Go error so callers
can check either way:

```go
if resp.Error != "" {
    return resp, errors.New(resp.Error)
}
```

### 4. Submit/key retry loop — `pkg/agent/exchange/submit/submit.go`

```go
// Run sends req repeatedly until the server acks or ctx is cancelled.
// req.DedupID must be set by the caller (generated once before the first call;
// reused on every retry so the server deduplicates).
func Run(ctx context.Context, cfg model.ServerConfig, req protocol.ClientMsg) error
```

Loop:
1. `instantread.Do(ctx, cfg, req)` → resp, err
2. `err == nil && resp.Error == ""` → return nil
3. Otherwise: exponential backoff (start 500ms, cap 30s), retry with identical
   req (same DedupID — critical).
4. ctx cancellation exits and returns `ctx.Err()`.

Caller is responsible for generating the dedup ID before the first call. Example
from routes:

```go
req := protocol.ClientMsg{
    Type:        protocol.MsgSubmit,
    DedupID:     newDedupID(), // uuid or random hex
    WorkspaceID: wsID,
    Text:        text,
}
submit.Run(ctx, serverCfg, req)
```

### 5. Catch-up long-poll loop — `pkg/agent/exchange/catchup/catchup.go`

```go
// Run long-polls the server for session output starting at offset.
// onLine is called for each received line in order.
// Returns nil when the session is closed (server sends Offset=-1).
// Retries transparently on connection errors.
func Run(ctx context.Context, cfg model.ServerConfig, sessionID string, offset int64, onLine func(offset int64, line []byte)) error
```

Loop:
1. `serverconn.OpenStream(ctx, cfg, ClientMsg{Type: MsgCatchUp, SessionID: sessionID, Offset: offset})`
2. Read streaming responses until stream closes or ctx cancels:
   - `resp.Error != ""` → close conn, backoff, retry outer loop from current offset
   - `resp.Offset == -1` → session closed → `conn.CloseWithError(0, ""); return nil`
   - Normal → `onLine(resp.Offset, resp.Line); offset = resp.Offset; continue`
3. Stream read error → close conn, backoff, retry outer loop from current offset.
4. ctx cancellation → return `ctx.Err()`.

Reading is done in its own inner loop (not via `ReadOne` — needs to handle the
streaming newline-per-message format). Use `bufio.Scanner` or `json.Decoder`
in a for loop over `resp` values.

Backoff: start 500ms, double, cap 30s — same as submit, single constant in a
shared `internal` helper or just inlined in both (they're small).

---

### 6. Agent config — `pkg/agent/model/model.go` (expanded)

Add `AgentConfig` alongside `ServerConfig`:

```go
type AgentConfig struct {
    Servers []ServerConfig `json:"servers"`
    Port    int            `json:"port,omitempty"` // 0 = pick a free port
}
```

**Config file:** `~/.res-remote/config.json` — JSON, no extra dep. Read at
startup; written when servers are added or removed via the routes API.

**Lockfile:** `~/.res-remote/agent.lock` — JSON `{"pid": N, "port": P}`.
The extension reads this to discover the agent's port. Agent writes it on start,
deletes it on stop. If the pid in the lockfile is not running, the extension
knows the agent crashed and can respawn.

Helper in `model`: `ConfigPath() string` and `LockfilePath() string` — both
use `os.UserHomeDir()` so they work on every platform without callers hardcoding
`~`.

### 7. Agent Start/Stop — `pkg/agent/agent.go`

```go
type Agent struct{ /* unexported */ }

func Start(ctx context.Context, cfg AgentConfig) (*Agent, error)
func (a *Agent) Stop()
```

`Start`:
1. Bind `127.0.0.1:<cfg.Port>` (if Port == 0, pick a free port via `:0`).
2. Build and register the HTTP mux (see Routes below).
3. Write lockfile.
4. Serve in a background goroutine; return immediately.

`Stop`: gracefully shut down HTTP server (`http.Server.Shutdown`), delete
lockfile.

The context passed to `Start` is used to shut down on cancellation (e.g. OS
signal from `cmd/res-remote-agent`). Routes handlers receive a per-request
context derived from the listener's base context, so in-flight requests cancel
cleanly when the agent stops.

### 8. Routes — `pkg/agent/routes/routes.go`

Standard-library `net/http` mux on `127.0.0.1`. All responses are JSON.
Errors return `{"error": "..."}` with an appropriate HTTP status (400 for bad
input, 502 when the server is unreachable, 404 when a name is not found in
config).

The routes struct holds a pointer to the live `AgentConfig` (mutated by
add/remove server handlers) and the path to the config file for persistence.

**WebSocket dep:** `github.com/gorilla/websocket` — only needed by the one
`/stream` endpoint; gorilla is the standard choice and has no transitive deps.

#### Local config endpoints (no server dial)

| Method | Path | Action |
|--------|------|--------|
| GET | `/servers` | Return `cfg.Servers` as `[{name, addr}]` — cert paths omitted |
| POST | `/servers` | Body: `{name, addr, cert_file, key_file, ca_file}`. Append to cfg, save. Error if name already exists. |
| DELETE | `/servers/{name}` | Remove from cfg, save. Error if name not found. |

#### Proxied via `instantread.Do`

Look up `ServerConfig` by name, call `instantread.Do` with the appropriate
`ClientMsg`, map the `ServerMsg` fields to a JSON response. Return 502 on dial
error.

| Method | Path | ClientMsg type | Notes |
|--------|------|---------------|-------|
| GET | `/servers/{name}/repos` | `MsgListRepos` | Returns `{repositories: [...]}` |
| POST | `/servers/{name}/repos` | `MsgRegisterRepo` | Body: `{remote_url}`. Returns `{repository_id}` |
| DELETE | `/servers/{name}/repos/{id}` | `MsgUnregisterRepo` | |
| GET | `/servers/{name}/workspaces` | `MsgListWorkspaces` | Returns `{workspaces: [...]}` |
| POST | `/servers/{name}/workspaces` | `MsgCreateWorkspace` | Body: `{repository_id, branch, adapter}`. Returns `{workspace_id}` |
| DELETE | `/servers/{name}/workspaces/{id}` | `MsgDeleteWorkspace` | |
| GET | `/servers/{name}/sessions` | `MsgListSessions` | Query: `?workspace_id=` maps to `ClientMsg.WorkspaceID` |
| GET | `/servers/{name}/workspaces/{id}/capture` | `MsgCapture` | Returns `{text}` |
| POST | `/servers/{name}/workspaces/{id}/git/commit` | `MsgGitCommit` | Body: `{message}` → `ClientMsg.Text` |
| POST | `/servers/{name}/workspaces/{id}/git/push` | `MsgGitPush` | |
| POST | `/servers/{name}/workspaces/{id}/git/pull` | `MsgGitPull` | |
| POST | `/servers/{name}/workspaces/{id}/git/rebase` | `MsgGitRebase` | Body: `{branch}` |
| POST | `/servers/{name}/workspaces/{id}/session/new` | `MsgNewSession` | |

#### Proxied via `submit.Run` (dedup retry)

| Method | Path | ClientMsg type | Body |
|--------|------|---------------|------|
| POST | `/servers/{name}/workspaces/{id}/submit` | `MsgSubmit` | `{text, dedup_id}` |
| POST | `/servers/{name}/workspaces/{id}/key` | `MsgKey` | `{keys: [...], dedup_id}` |

`dedup_id` is generated client-side (extension) before the first call and
reused on retries at the HTTP level. The routes layer passes it straight through
to `submit.Run` as `ClientMsg.DedupID` — no generation here.

#### WebSocket catch-up stream

`WS /servers/{name}/sessions/{id}/stream?offset=N`

Handler:
1. Upgrade the HTTP connection to WebSocket (gorilla).
2. Parse `offset` from query param (default 0).
3. Call `catchup.Run(ctx, serverCfg, sessionID, offset, func(off int64, line []byte) { ws.WriteJSON(...) })`.
4. On `catchup.Run` returning nil (session closed): close WS normally.
5. On error or ctx cancel: close WS with an error frame.

Each message written to the WS is `{"offset": N, "line": "<base64 or raw>"}`.
Since `line` is `[]byte`, encode as base64 in JSON (standard `json.Marshal`
behavior for `[]byte`) — the extension decodes it. This matches the existing
`ServerMsg.Line []byte` field behavior.

---

## Files touched

| File | Change |
|------|--------|
| `pkg/agent/model/model.go` | Write: `ServerConfig`, `AgentConfig`, `ConfigPath`, `LockfilePath` |
| `pkg/agent/serverconn/conn.go` | New package: `OpenStream`, `ReadOne` |
| `pkg/agent/exchange/instantread/instantread.go` | Write: `Do` |
| `pkg/agent/exchange/submit/submit.go` | Write: `Run` |
| `pkg/agent/exchange/catchup/catchup.go` | Write: `Run` |
| `pkg/agent/routes/routes.go` | Write: HTTP mux + WS handler |
| `pkg/agent/agent.go` | Write: `Start`, `Stop` |
| `cmd/res-remote-agent/main.go` | Write: read config, call `agent.Start`, handle SIGINT/SIGTERM |
| `go.mod` / `go.sum` | Add `github.com/gorilla/websocket` |

**Not changing:** `pkg/agent/app/`, `pkg/agent/infra/`, `pkg/agent/locale/`,
`pkg/agent/errorcode/`, `mobile/agentbind/` — still stubs, out of scope.

---

## Wire flow summary

```
[extension / webui]  ←HTTP/WS→  [agent routes]  ←QUIC→  [server]

GET /servers/{name}/repos
  └─ instantread.Do(MsgListRepos) → ServerMsg{Repositories}

POST /servers/{name}/workspaces
  └─ instantread.Do(MsgCreateWorkspace) → ServerMsg{WorkspaceID}

POST /servers/{name}/workspaces/{id}/submit  {text, dedup_id}
  └─ submit.Run(MsgSubmit, DedupID=...) → retries until ack

WS /servers/{name}/sessions/{id}/stream?offset=0
  └─ catchup.Run(sessionID, offset, fn) → streams JSON frames until session closed
```

---

## Verification

1. `go build ./...` from `core/` — no compile errors.
2. `cmd/res-remote-agent` starts, writes lockfile, listens on the recorded port.
3. `curl localhost:<port>/servers` returns `[]` on a fresh config.
4. `POST /servers` adds a server entry; `GET /servers` returns it.
5. With server running: `GET /servers/{name}/repos` returns the repo list.
6. `POST /servers/{name}/repos` → repo appears in subsequent list call.
7. `POST /servers/{name}/workspaces` → workspace appears; tmux session starts on server.
8. `POST .../submit` with a known dedup ID; kill server mid-flight, restart — verify exactly one submit lands.
9. `WS .../sessions/{id}/stream` — receive lines; kill server, restart — stream resumes from last offset without gaps or duplicates.
