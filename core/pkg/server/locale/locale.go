package locale

const (
	ErrWorkspaceNotFound  = "workspace not found"
	ErrSessionNotFound    = "session not found"
	ErrDeviceNotFound     = "device not found"
	ErrRepoNotFound       = "repository not found"
	ErrRepoAlreadyExists  = "repository already registered"
	ErrRepoHasWorkspaces  = "repository has active workspaces"
	ErrAlreadyExists      = "already exists"
	ErrGitFailed          = "git operation failed"
	ErrNoBridge           = "no active tmux bridge for workspace"
	ErrNoActiveSession    = "no active session for workspace"
)
