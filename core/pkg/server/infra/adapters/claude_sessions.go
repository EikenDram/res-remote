package adapters

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/EikenDram/res-remote/core/pkg/server/app"
)

// ClaudeWatcher implements app.SessionWatcher for Claude Code.
// It polls the Claude Code projects directory for new .jsonl session files.
type ClaudeWatcher struct {
	projectsDir string // e.g. /home/user/.claude/projects
}

func NewClaudeWatcher(projectsDir string) *ClaudeWatcher {
	return &ClaudeWatcher{projectsDir: projectsDir}
}

// encodeProjectPath encodes a worktree path the same way Claude Code does
// when naming its projects directory: all path separators and colons become hyphens.
func encodeProjectPath(path string) string {
	return strings.NewReplacer(":", "-", "/", "-", "\\", "-").Replace(path)
}

// WorkspaceDir returns the Claude Code projects directory for a given worktree path.
func (w *ClaudeWatcher) WorkspaceDir(worktreePath string) string {
	return filepath.Join(w.projectsDir, encodeProjectPath(worktreePath))
}

// Watch polls dir for new .jsonl files and emits SessionOpened for each one.
// The previous active session is implicitly closed by app.handleSessionEvent
// when a new one opens. Explicit closes are handled by MsgNewSession directly
// in app.go. No inactivity-based close detection — that would spuriously close
// sessions during long-running Claude tasks.
func (w *ClaudeWatcher) Watch(ctx context.Context, worktreePath string, events chan<- app.SessionEvent) {
	dir := w.WorkspaceDir(worktreePath)
	known := map[string]bool{}

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
					continue
				}
				path := filepath.Join(dir, e.Name())
				if known[path] {
					continue
				}
				known[path] = true
				select {
				case events <- app.SessionEvent{Kind: app.SessionOpened, ContentPath: path}:
				case <-ctx.Done():
					return
				}
			}
		}
	}
}
