package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/EikenDram/res-remote/core/pkg/protocol"
	"github.com/EikenDram/res-remote/core/pkg/server/locale"
	"github.com/EikenDram/res-remote/core/pkg/server/model"
)

// Version is set at build time via -ldflags "-X github.com/EikenDram/res-remote/core/pkg/server/app.Version=x.y.z".
var Version = "dev"

type App struct {
	mu        sync.RWMutex
	reg       *model.Registry
	store     RegistryStore
	bridges   map[string]TmuxDriver  // workspace ID → bridge
	watchers  map[string]context.CancelFunc // workspace ID → watcher cancel
	factory   BridgeFactory
	git       GitClient
	sw        SessionWatcher
	reposPath string
	dedup     sync.Map // dedupID → protocol.ServerMsg
}

func New(store RegistryStore, git GitClient, factory BridgeFactory, sw SessionWatcher, reposPath string) (*App, error) {
	reg, err := store.Load()
	if err != nil {
		return nil, fmt.Errorf("load registry: %w", err)
	}
	a := &App{
		reg:       reg,
		store:     store,
		bridges:   make(map[string]TmuxDriver),
		watchers:  make(map[string]context.CancelFunc),
		factory:   factory,
		git:       git,
		sw:        sw,
		reposPath: reposPath,
	}
	return a, nil
}

// StartWorkspaceBridges starts tmux bridges and session watchers for all existing
// workspaces and must be called after New, before Serve.
func (a *App) StartWorkspaceBridges() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, ws := range a.reg.Workspaces {
		b := a.factory(ws.TmuxPaneName, ws.WorktreePath)
		if err := b.Start(); err != nil {
			return fmt.Errorf("start bridge for workspace %s: %w", ws.ID, err)
		}
		a.bridges[ws.ID] = b
		ctx, cancel := context.WithCancel(context.Background())
		a.watchers[ws.ID] = cancel
		go a.watchSessions(ctx, ws.ID, ws.WorktreePath)
	}
	return nil
}

// StopWorkspaceBridges stops all tmux bridges and session watchers cleanly.
func (a *App) StopWorkspaceBridges() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, b := range a.bridges {
		b.Stop()
	}
	for _, cancel := range a.watchers {
		cancel()
	}
}

// HandleMsg dispatches a client request and returns a response. Catchup is
// handled separately by exchange.go (it's a streaming operation).
func (a *App) HandleMsg(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	if req.DedupID != "" {
		if v, ok := a.dedup.Load(req.DedupID); ok {
			return v.(protocol.ServerMsg)
		}
	}

	var resp protocol.ServerMsg
	switch req.Type {
	case protocol.MsgVersion:
		resp = protocol.ServerMsg{Type: protocol.MsgVersion, Version: Version}
	case protocol.MsgInstantRead:
		resp = protocol.ServerMsg{Type: protocol.MsgInstantRead}
	case protocol.MsgListRepos:
		resp = a.listRepos()
	case protocol.MsgRegisterRepo:
		resp = a.registerRepo(ctx, req)
	case protocol.MsgUnregisterRepo:
		resp = a.unregisterRepo(ctx, req)
	case protocol.MsgListWorkspaces:
		resp = a.listWorkspaces()
	case protocol.MsgListSessions:
		resp = a.listSessions(req.WorkspaceID)
	case protocol.MsgListDevices:
		resp = a.listDevices()
	case protocol.MsgSubmit:
		resp = a.submit(ctx, req)
	case protocol.MsgKey:
		resp = a.key(ctx, req)
	case protocol.MsgCapture:
		resp = a.capture(ctx, req)
	case protocol.MsgCreateWorkspace:
		resp = a.createWorkspace(ctx, req)
	case protocol.MsgDeleteWorkspace:
		resp = a.deleteWorkspace(ctx, req)
	case protocol.MsgNewSession:
		resp = a.newSession(req)
	case protocol.MsgGitCommit:
		resp = a.gitCommit(ctx, req)
	case protocol.MsgGitPush:
		resp = a.gitPush(ctx, req)
	case protocol.MsgGitPull:
		resp = a.gitPull(ctx, req)
	case protocol.MsgGitRebase:
		resp = a.gitRebase(ctx, req)
	case protocol.MsgRevokeDevice:
		resp = a.revokeDevice(req)
	default:
		resp = errResp(fmt.Sprintf("unknown type: %s", req.Type))
	}

	if req.DedupID != "" {
		a.dedup.Store(req.DedupID, resp)
	}
	return resp
}

// SessionByID returns a copy of the session with the given ID, or nil.
func (a *App) SessionByID(id string) *model.Session {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for i := range a.reg.Sessions {
		if a.reg.Sessions[i].ID == id {
			s := a.reg.Sessions[i]
			return &s
		}
	}
	return nil
}

// --- session watcher ---

func (a *App) watchSessions(ctx context.Context, workspaceID, worktreePath string) {
	ch := make(chan SessionEvent, 8)
	go a.sw.Watch(ctx, worktreePath, ch)
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			a.handleSessionEvent(workspaceID, ev)
		}
	}
}

func (a *App) handleSessionEvent(workspaceID string, ev SessionEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()

	ws := a.workspaceByIDLocked(workspaceID)
	if ws == nil {
		return
	}

	now := time.Now()
	switch ev.Kind {
	case SessionOpened:
		// close any current active session for this workspace
		for i := range a.reg.Sessions {
			s := &a.reg.Sessions[i]
			if s.WorkspaceID == workspaceID && s.Status == "active" {
				s.Status = "closed"
				s.ClosedAt = &now
			}
		}
		a.reg.Sessions = append(a.reg.Sessions, model.Session{
			ID:          newID(),
			WorkspaceID: workspaceID,
			Adapter:     ws.Adapter,
			ContentPath: ev.ContentPath,
			Status:      "active",
			CreatedAt:   now,
		})
		_ = a.store.Save(a.reg)

	case SessionClosed:
		for i := range a.reg.Sessions {
			s := &a.reg.Sessions[i]
			if s.WorkspaceID == workspaceID && s.ContentPath == ev.ContentPath && s.Status == "active" {
				s.Status = "closed"
				s.ClosedAt = &now
				break
			}
		}
		_ = a.store.Save(a.reg)
	}
}

// --- repo mutations ---

func (a *App) listRepos() protocol.ServerMsg {
	a.mu.RLock()
	defer a.mu.RUnlock()
	repos := make([]model.Repository, len(a.reg.Repositories))
	copy(repos, a.reg.Repositories)
	return protocol.ServerMsg{Type: protocol.MsgListRepos, Repositories: repos}
}

func (a *App) registerRepo(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	a.mu.RLock()
	for _, r := range a.reg.Repositories {
		if r.RemoteURL == req.RemoteURL {
			a.mu.RUnlock()
			return errResp(locale.ErrRepoAlreadyExists)
		}
	}
	a.mu.RUnlock()

	id := newID()
	barePath := filepath.Join(a.reposPath, id, "bare")
	if err := a.git.Clone(ctx, req.RemoteURL, barePath); err != nil {
		return errResp(err.Error())
	}

	repo := model.Repository{
		ID:        id,
		RemoteURL: req.RemoteURL,
		BarePath:  barePath,
		CreatedAt: time.Now(),
	}
	a.mu.Lock()
	a.reg.Repositories = append(a.reg.Repositories, repo)
	_ = a.store.Save(a.reg)
	a.mu.Unlock()

	return protocol.ServerMsg{Type: protocol.MsgRegisterRepo, RepositoryID: id}
}

func (a *App) unregisterRepo(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	a.mu.Lock()

	repoIdx := -1
	for i, r := range a.reg.Repositories {
		if r.ID == req.RepositoryID {
			repoIdx = i
			break
		}
	}
	if repoIdx == -1 {
		a.mu.Unlock()
		return errResp(locale.ErrRepoNotFound)
	}
	for _, ws := range a.reg.Workspaces {
		if ws.RepositoryID == req.RepositoryID {
			a.mu.Unlock()
			return errResp(locale.ErrRepoHasWorkspaces)
		}
	}

	repo := a.reg.Repositories[repoIdx]
	a.reg.Repositories = append(a.reg.Repositories[:repoIdx], a.reg.Repositories[repoIdx+1:]...)
	_ = a.store.Save(a.reg)
	a.mu.Unlock()

	_ = os.RemoveAll(filepath.Dir(repo.BarePath)) // remove <reposPath>/<repoID>/
	return protocol.ServerMsg{Type: protocol.MsgUnregisterRepo}
}

// --- reads ---

func (a *App) listWorkspaces() protocol.ServerMsg {
	a.mu.RLock()
	defer a.mu.RUnlock()
	ws := make([]model.Workspace, len(a.reg.Workspaces))
	copy(ws, a.reg.Workspaces)
	return protocol.ServerMsg{Type: protocol.MsgListWorkspaces, Workspaces: ws}
}

func (a *App) listSessions(workspaceID string) protocol.ServerMsg {
	a.mu.RLock()
	defer a.mu.RUnlock()
	var out []model.Session
	for _, s := range a.reg.Sessions {
		if workspaceID == "" || s.WorkspaceID == workspaceID {
			out = append(out, s)
		}
	}
	return protocol.ServerMsg{Type: protocol.MsgListSessions, Sessions: out}
}

func (a *App) listDevices() protocol.ServerMsg {
	a.mu.RLock()
	defer a.mu.RUnlock()
	devs := make([]model.Device, len(a.reg.Devices))
	copy(devs, a.reg.Devices)
	return protocol.ServerMsg{Type: protocol.MsgListDevices, Devices: devs}
}

// --- tmux passthrough ---

func (a *App) submit(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	b, ok := a.bridge(req.WorkspaceID)
	if !ok {
		return errResp(locale.ErrNoBridge)
	}
	if err := b.SendInput(req.Text); err != nil {
		return errResp(err.Error())
	}
	return protocol.ServerMsg{Type: protocol.MsgSubmit}
}

func (a *App) key(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	b, ok := a.bridge(req.WorkspaceID)
	if !ok {
		return errResp(locale.ErrNoBridge)
	}
	if err := b.SendKeys(req.Keys...); err != nil {
		return errResp(err.Error())
	}
	return protocol.ServerMsg{Type: protocol.MsgKey}
}

func (a *App) capture(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	b, ok := a.bridge(req.WorkspaceID)
	if !ok {
		return errResp(locale.ErrNoBridge)
	}
	out, err := b.Capture()
	if err != nil {
		return errResp(err.Error())
	}
	return protocol.ServerMsg{Type: protocol.MsgCapture, Text: out}
}

// --- workspace mutations ---

func (a *App) createWorkspace(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	a.mu.RLock()
	repo := a.repoByID(req.RepositoryID)
	a.mu.RUnlock()
	if repo == nil {
		return errResp(locale.ErrRepoNotFound)
	}

	adapter := req.Adapter
	if adapter == "" {
		adapter = "claude"
	}
	id := newID()
	pane := "rr-" + id[:8]
	worktreePath := filepath.Join(a.reposPath, repo.ID, id)

	if err := a.git.CreateWorktree(ctx, repo.BarePath, worktreePath, req.Branch); err != nil {
		return errResp(err.Error())
	}

	ws := model.Workspace{
		ID:           id,
		RepositoryID: repo.ID,
		Branch:       req.Branch,
		WorktreePath: worktreePath,
		Adapter:      adapter,
		TmuxPaneName: pane,
		CreatedAt:    time.Now(),
	}
	b := a.factory(pane, worktreePath)
	if err := b.Start(); err != nil {
		return errResp(fmt.Sprintf("start tmux: %s", err))
	}

	a.mu.Lock()
	a.reg.Workspaces = append(a.reg.Workspaces, ws)
	a.bridges[id] = b
	ctx2, cancel := context.WithCancel(context.Background())
	a.watchers[id] = cancel
	_ = a.store.Save(a.reg)
	a.mu.Unlock()

	go a.watchSessions(ctx2, id, worktreePath)

	return protocol.ServerMsg{Type: protocol.MsgCreateWorkspace, WorkspaceID: id}
}

func (a *App) deleteWorkspace(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	a.mu.Lock()

	idx := -1
	for i, ws := range a.reg.Workspaces {
		if ws.ID == req.WorkspaceID {
			idx = i
			break
		}
	}
	if idx == -1 {
		a.mu.Unlock()
		return errResp(locale.ErrWorkspaceNotFound)
	}

	ws := a.reg.Workspaces[idx]
	repo := a.repoByID(ws.RepositoryID)

	if b, ok := a.bridges[req.WorkspaceID]; ok {
		b.Stop()
		delete(a.bridges, req.WorkspaceID)
	}
	if cancel, ok := a.watchers[req.WorkspaceID]; ok {
		cancel()
		delete(a.watchers, req.WorkspaceID)
	}
	a.reg.Workspaces = append(a.reg.Workspaces[:idx], a.reg.Workspaces[idx+1:]...)
	_ = a.store.Save(a.reg)
	a.mu.Unlock()

	if repo != nil {
		_ = a.git.RemoveWorktree(ctx, repo.BarePath, ws.WorktreePath)
	}
	return protocol.ServerMsg{Type: protocol.MsgDeleteWorkspace}
}

func (a *App) newSession(req protocol.ClientMsg) protocol.ServerMsg {
	b, ok := a.bridge(req.WorkspaceID)
	if !ok {
		return errResp(locale.ErrNoBridge)
	}
	if err := b.SendInput("/clear\n"); err != nil {
		return errResp(err.Error())
	}
	// We know the current session is ending now, so close it immediately.
	// The watcher will open a new Session when Claude Code creates the next JSONL file.
	a.mu.Lock()
	now := time.Now()
	for i := range a.reg.Sessions {
		s := &a.reg.Sessions[i]
		if s.WorkspaceID == req.WorkspaceID && s.Status == "active" {
			s.Status = "closed"
			s.ClosedAt = &now
			break
		}
	}
	_ = a.store.Save(a.reg)
	a.mu.Unlock()
	return protocol.ServerMsg{Type: protocol.MsgNewSession}
}

// --- git mutations ---

func (a *App) gitCommit(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	ws := a.workspaceByID(req.WorkspaceID)
	if ws == nil {
		return errResp(locale.ErrWorkspaceNotFound)
	}
	if err := a.git.Commit(ctx, ws.WorktreePath, req.Text); err != nil {
		return errResp(err.Error())
	}
	return protocol.ServerMsg{Type: protocol.MsgGitCommit}
}

func (a *App) gitPush(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	ws := a.workspaceByID(req.WorkspaceID)
	if ws == nil {
		return errResp(locale.ErrWorkspaceNotFound)
	}
	if err := a.git.Push(ctx, ws.WorktreePath); err != nil {
		return errResp(err.Error())
	}
	return protocol.ServerMsg{Type: protocol.MsgGitPush}
}

func (a *App) gitPull(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	ws := a.workspaceByID(req.WorkspaceID)
	if ws == nil {
		return errResp(locale.ErrWorkspaceNotFound)
	}
	if err := a.git.Pull(ctx, ws.WorktreePath); err != nil {
		return errResp(err.Error())
	}
	return protocol.ServerMsg{Type: protocol.MsgGitPull}
}

func (a *App) gitRebase(ctx context.Context, req protocol.ClientMsg) protocol.ServerMsg {
	ws := a.workspaceByID(req.WorkspaceID)
	if ws == nil {
		return errResp(locale.ErrWorkspaceNotFound)
	}
	if err := a.git.Rebase(ctx, ws.WorktreePath, req.Branch); err != nil {
		return errResp(err.Error())
	}
	return protocol.ServerMsg{Type: protocol.MsgGitRebase}
}

// --- device ---

func (a *App) revokeDevice(req protocol.ClientMsg) protocol.ServerMsg {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.reg.Devices {
		if a.reg.Devices[i].Name == req.DeviceName {
			a.reg.Devices[i].Revoked = true
			_ = a.store.Save(a.reg)
			return protocol.ServerMsg{Type: protocol.MsgRevokeDevice}
		}
	}
	return errResp(locale.ErrDeviceNotFound)
}

// --- helpers ---

func (a *App) bridge(workspaceID string) (TmuxDriver, bool) {
	a.mu.RLock()
	b, ok := a.bridges[workspaceID]
	a.mu.RUnlock()
	return b, ok
}

func (a *App) repoByID(id string) *model.Repository {
	for i := range a.reg.Repositories {
		if a.reg.Repositories[i].ID == id {
			r := a.reg.Repositories[i]
			return &r
		}
	}
	return nil
}

func (a *App) workspaceByID(id string) *model.Workspace {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.workspaceByIDLocked(id)
}

func (a *App) workspaceByIDLocked(id string) *model.Workspace {
	for i := range a.reg.Workspaces {
		if a.reg.Workspaces[i].ID == id {
			ws := a.reg.Workspaces[i]
			return &ws
		}
	}
	return nil
}

func errResp(msg string) protocol.ServerMsg {
	return protocol.ServerMsg{Error: msg}
}

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}
