package app

import (
	"context"

	"github.com/EikenDram/res-remote/core/pkg/server/model"
)

type RegistryStore interface {
	Load() (*model.Registry, error)
	Save(*model.Registry) error
}

type GitClient interface {
	Clone(ctx context.Context, remoteURL, barePath string) error
	CreateWorktree(ctx context.Context, barePath, worktreePath, branch string) error
	RemoveWorktree(ctx context.Context, barePath, worktreePath string) error
	Commit(ctx context.Context, path, message string) error
	Push(ctx context.Context, path string) error
	Pull(ctx context.Context, path string) error
	Rebase(ctx context.Context, path, onto string) error
}

type TmuxDriver interface {
	Start() error
	Stop() error
	SendInput(text string) error
	SendKeys(keys ...string) error
	Capture() (string, error)
}

// SessionWatcher detects session lifecycle events for a workspace's tool adapter.
type SessionWatcher interface {
	Watch(ctx context.Context, worktreePath string, events chan<- SessionEvent)
}

type SessionEventKind int

const (
	SessionOpened SessionEventKind = iota
	SessionClosed
)

type SessionEvent struct {
	Kind        SessionEventKind
	ContentPath string
}

// BridgeFactory creates a TmuxDriver for the given tmux pane name and working directory.
type BridgeFactory func(paneName, dir string) TmuxDriver
