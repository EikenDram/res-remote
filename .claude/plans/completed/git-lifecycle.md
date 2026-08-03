# Plan: Git Lifecycle Implementation

## Context

The `createWorkspace` handler in `app.go` is a placeholder — it records `req.RemoteURL` verbatim as `WorktreePath` and never touches git. The `deleteWorkspace` handler never cleans up the worktree. The `Repository` model already has `BarePath` anticipating the bare-clone+worktree pattern, but nothing populates it. The `GitClient` interface only has the four mutation ops (`Commit`, `Push`, `Pull`, `Rebase`) and has no lifecycle ops. There are no protocol messages for repo management at all.

The work here wires up what was always intended: repos are first-class managed objects (bare clones), workspaces are worktrees on top of them.

---

## What changes

### 1. Protocol — `core/pkg/protocol/protocol.go`

Add message types:
```go
MsgListRepos      MsgType = "list_repos"
MsgRegisterRepo   MsgType = "register_repo"   // does git clone --bare
MsgUnregisterRepo MsgType = "unregister_repo"
```

Add to `ClientMsg`:
```go
RepositoryID string `json:"repository_id,omitempty"` // create_workspace, delete_repo
```

Add to `ServerMsg`:
```go
RepositoryID  string             `json:"repository_id,omitempty"`  // register_repo response
Repositories  []model.Repository `json:"repositories,omitempty"`   // list_repos response
```

### 2. Extend `GitClient` interface — `core/pkg/server/app/interfaces.go`

Add three methods:
```go
Clone(ctx context.Context, remoteURL, barePath string) error
CreateWorktree(ctx context.Context, barePath, worktreePath, branch string) error
RemoveWorktree(ctx context.Context, barePath, worktreePath string) error
```

Update `BridgeFactory` to `func(paneName, dir string) TmuxDriver`.

### 3. Implement new git ops — `core/pkg/server/infra/gitops/gitops.go`

```
Clone          → git clone --bare <remoteURL> <barePath>
CreateWorktree → git -C <barePath> worktree add <worktreePath> <branch>
                   (attempt; if branch doesn't exist, retry with -b <branch>)
RemoveWorktree → git -C <barePath> worktree remove --force <worktreePath>
```

All use the existing `run()` helper with 30s timeout.

### 4. Add `dir` to `tmuxbridge` — `core/pkg/server/infra/tmuxbridge/tmuxbridge.go`

`Start()` currently calls `tmux new-session -d -s <session>` with no working directory. Add a `dir string` field:

```go
func New(session, dir string) *Bridge
// Start: tmux new-session -d -s <session> -c <dir>
```

### 5. Add `ReposPath` to server config — `core/pkg/server/cli/cli.go`

```go
ReposPath string `yaml:"repos_path"` // default: "repos"
```

Default to `"repos"` when empty. Pass to `App`.

### 6. Thread `reposPath` into `App` — `core/pkg/server/app/app.go`

Add `reposPath string` field. Update `New(store, git, factory, reposPath)`. Compute paths:
```
barePath     = filepath.Join(reposPath, repoID, "bare")
worktreePath = filepath.Join(reposPath, repoID, wsID)
```

Resulting on-disk layout:
```
repos/
  <repoID>/
    bare/       ← git clone --bare target
    <wsID>/     ← checked-out worktree
    <wsID2>/    ← another worktree on a different branch
```

### 7. New repo handlers — `core/pkg/server/app/app.go`

**`listRepos`** — read lock, copy `reg.Repositories`, return `MsgListRepos`.

**`registerRepo(ctx, req)`**:
1. Check no existing repo has the same `RemoteURL` → return error if duplicate.
2. `id := newID()`, `barePath := filepath.Join(reposPath, id)`.
3. Call `git.Clone(ctx, req.RemoteURL, barePath)`.
4. Append `model.Repository{ID: id, RemoteURL: req.RemoteURL, BarePath: barePath, CreatedAt: now}` to registry, save.
5. Return `ServerMsg{Type: MsgRegisterRepo, RepositoryID: id}`.

**`unregisterRepo(ctx, req)`**:
1. Find repo by `req.RepositoryID` → error if not found.
2. Check no workspace has `RepositoryID == req.RepositoryID` → error if any exist (caller must delete workspaces first).
3. `os.RemoveAll(repo.BarePath)`.
4. Remove from `reg.Repositories`, save.
5. Return `ServerMsg{Type: MsgUnregisterRepo}`.

Dispatch all three in `HandleMsg`.

### 8. Fix `createWorkspace` — `core/pkg/server/app/app.go`

Replace the placeholder. Steps:
1. Look up repo by `req.RepositoryID` → error if not found.
2. `worktreePath := filepath.Join(reposPath, repo.ID, "worktrees", wsID)`.
3. Call `git.CreateWorktree(ctx, repo.BarePath, worktreePath, branch)`.
4. Set `ws.RepositoryID = req.RepositoryID`, `ws.WorktreePath = worktreePath`.
5. Save registry, start bridge with `dir = worktreePath`.

### 9. Fix `deleteWorkspace` — `core/pkg/server/app/app.go`

After stopping bridge and removing workspace from slice:
1. Look up repo by `ws.RepositoryID`.
2. Call `git.RemoveWorktree(ctx, repo.BarePath, ws.WorktreePath)` — log failure, don't return error.

### 10. Update call sites — `core/pkg/server/cli/cli.go`

- Pass `cfg.ReposPath` to `app.New`.
- Update factory closure to `func(paneName, dir string) TmuxDriver { return tmuxbridge.New(paneName, dir) }`.
- In `StartWorkspaceBridges`, pass `ws.WorktreePath` as `dir`.

---

## Files touched

| File | Change |
|------|--------|
| `core/pkg/protocol/protocol.go` | Add 3 msg types; add `RepositoryID`, `Repositories` fields |
| `core/pkg/server/app/interfaces.go` | Add 3 methods to `GitClient`; update `BridgeFactory` sig |
| `core/pkg/server/infra/gitops/gitops.go` | Implement `Clone`, `CreateWorktree`, `RemoveWorktree` |
| `core/pkg/server/infra/tmuxbridge/tmuxbridge.go` | Add `dir` field; pass `-c <dir>` to `new-session` |
| `core/pkg/server/app/app.go` | Add `reposPath`; new repo handlers; fix workspace lifecycle; update `New` sig |
| `core/pkg/server/cli/cli.go` | Add `ReposPath` to `Config`; pass to `app.New`; update factory |

**Not changing:** `model.go`, `registry.go` — already correct.

---

## Client flow (after this change)

```
MsgRegisterRepo{RemoteURL: "..."} → {RepositoryID: "abc"}   // clones bare
MsgCreateWorkspace{RepositoryID: "abc", Branch: "main"}      // creates worktree
MsgDeleteWorkspace{WorkspaceID: "xyz"}                        // removes worktree
MsgUnregisterRepo{RepositoryID: "abc"}                            // removes bare clone
```

---

## Verification

1. `go build ./...` from `core/` — no compile errors.
2. Send `MsgRegisterRepo` → check `repos/<repoID>/` is a bare clone on disk and repo appears in `MsgListRepos`.
3. Send `MsgCreateWorkspace` → check `repos/<repoID>/worktrees/<wsID>/` exists and tmux session starts there.
4. Send `MsgDeleteWorkspace` → worktree directory gone.
5. Send `MsgUnregisterRepo` → bare clone directory gone.
6. Existing git mutation handlers (`gitCommit`, `gitPush`, etc.) resolve path via `workspaceByID` — no change needed.
