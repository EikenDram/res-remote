# Plan: Agent-side session history cache

## Context

The agent is currently a pure proxy — session output is streamed live from the server via `catchup.Run` with no local persistence. When the WS client reconnects it re-requests from `offset` and the server re-streams. There is no way to browse past (closed) sessions offline.

Design decisions already resolved in `model.md`:
- SQLite via `modernc.org/sqlite` (pure Go, no cgo — required for Android gomobile)
- Data dir injected via `cfg`, not fixed at build time (`gomobile`-bound code has no Android `Context`)
- Agent caches whatever it streams — offline browsing works without server-side storage
- Port: `LocalHistoryStore` in `pkg/agent/app/interfaces.go` (currently a stub)

---

## Files to create / modify

### 1. `pkg/agent/app/interfaces.go` — define the port

```go
package app

type CachedLine struct {
    Offset int64
    Data   []byte
}

type LocalHistoryStore interface {
    AppendLines(serverName, sessionID string, lines []CachedLine) error
    GetLines(serverName, sessionID string) ([]CachedLine, error)
}
```

### 2. `pkg/agent/infra/historystore.go` — SQLite implementation

One table. `INSERT OR IGNORE` on `(server_name, session_id, offset)` — handles reconnect re-streaming cleanly (duplicate offsets are silently dropped).

```sql
CREATE TABLE IF NOT EXISTS lines (
    server_name TEXT    NOT NULL,
    session_id  TEXT    NOT NULL,
    offset      INTEGER NOT NULL,
    data        BLOB    NOT NULL,
    PRIMARY KEY (server_name, session_id, offset)
);
```

```go
type SQLiteHistoryStore struct{ db *sql.DB }

func NewSQLiteHistoryStore(dataDir string) (*SQLiteHistoryStore, error)
// opens/creates the SQLite file at dataDir/history.db
// runs CREATE TABLE IF NOT EXISTS on first open

func (s *SQLiteHistoryStore) AppendLines(serverName, sessionID string, lines []CachedLine) error
// single transaction, INSERT OR IGNORE per line

func (s *SQLiteHistoryStore) GetLines(serverName, sessionID string) ([]CachedLine, error)
// SELECT offset, data ... ORDER BY offset ASC
```

Dependency: `modernc.org/sqlite` (already planned; add to `go.mod`).

### 3. `pkg/agent/app/app.go` — business logic

```go
type App struct{ store LocalHistoryStore }

func New(store LocalHistoryStore) *App

// StreamSession runs catchup and persists each line as it arrives.
// onLine is called for every line in order (same signature as catchup.Run's callback).
func (a *App) StreamSession(
    ctx context.Context,
    serverName string,
    cfg model.ServerConfig,
    sessionID string,
    offset int64,
    onLine func(offset int64, line []byte),
) error

// GetCachedLines returns all locally stored lines for a session.
func (a *App) GetCachedLines(serverName, sessionID string) ([]CachedLine, error)
```

`StreamSession` wraps `catchup.Run`: the inner `onLine` callback (a) calls the caller's `onLine`, then (b) calls `store.AppendLines` with a single-element slice. Persistence failure is logged but does not abort the stream — the WS client must not be disrupted by a disk error.

### 4. `pkg/agent/model/model.go` — add data dir

```go
type AgentConfig struct {
    Servers []ServerConfig `json:"servers"`
    Port    int            `json:"port,omitempty"`
    DataDir string         `json:"data_dir,omitempty"` // defaults to ~/.res-remote/data
}

func (c AgentConfig) ResolvedDataDir() (string, error)
// returns DataDir if non-empty, otherwise ~/.res-remote/data
```

### 5. `pkg/agent/agent.go` — wire up the store

In `Start`:
1. Resolve `cfg.ResolvedDataDir()`, create dir with `os.MkdirAll`.
2. `store, err := infra.NewSQLiteHistoryStore(dataDir)` — fail fast if DB can't open.
3. `app := app.New(store)` — pass to routes.

`routes.New` signature gains `*app.App`:
```go
func New(cfg *model.AgentConfig, cfgPath string, app *app.App) *Routes
```

### 6. `pkg/agent/routes/routes.go` — two changes

**a. `streamSession` — write to cache as lines arrive**

Replace the direct `catchup.Run` call:
```go
// before
err = catchup.Run(ctx, srv, sessionID, offset, func(off int64, line []byte) {
    wsConn.WriteJSON(frame{Offset: off, Line: line})
})

// after
err = r.app.StreamSession(ctx, srv.Name, srv, sessionID, offset, func(off int64, line []byte) {
    wsConn.WriteJSON(frame{Offset: off, Line: line})
})
```

**b. New `GET /servers/{name}/sessions/{id}/history` endpoint**

Returns all cached lines for a past session, no server round-trip required:
```go
mux.HandleFunc("GET /servers/{name}/sessions/{id}/history", r.sessionHistory)
```

Response:
```json
{
  "lines": [
    { "offset": 0, "line": "<base64>" },
    { "offset": 1, "line": "<base64>" }
  ]
}
```

Returns 200 with empty `lines` array if session not cached yet (client handles the gap).

---

## Steps

1. `pkg/agent/app/interfaces.go` — write `CachedLine` + `LocalHistoryStore` interface  
   → verify: `go build ./pkg/agent/app/...` passes

2. `pkg/agent/infra/historystore.go` — SQLite store implementation  
   → verify: `go build ./pkg/agent/infra/...` passes; `go test ./pkg/agent/infra/...` (write a small table test)

3. `pkg/agent/app/app.go` — `App` struct + `StreamSession` + `GetCachedLines`  
   → verify: `go build ./pkg/agent/app/...` passes

4. `pkg/agent/model/model.go` — add `DataDir` + `ResolvedDataDir()`  
   → verify: `go build ./pkg/agent/model/...` passes

5. `pkg/agent/agent.go` + `pkg/agent/routes/routes.go` — wire store, thread `*app.App` through, update `streamSession`, add `/history` endpoint  
   → verify: `go build ./...` from `core/` passes

---

## Out of scope

- Server-side history storage (`model.md`'s optional `storage.history` block) — not needed for agent-only cache
- History fetch from server for sessions the agent missed (gap-filling) — requires server-side storage to be built first
- Text search over history — future, noted in `model.md`
- History pruning / size limits — not designed yet; SQLite grows unbounded for now
