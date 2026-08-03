package model

import "time"

type Repository struct {
	ID        string    `json:"id"`
	RemoteURL string    `json:"remote_url"`
	BarePath  string    `json:"bare_path"`
	CreatedAt time.Time `json:"created_at"`
}

type Workspace struct {
	ID           string    `json:"id"`
	RepositoryID string    `json:"repository_id"`
	Branch       string    `json:"branch"`
	WorktreePath string    `json:"worktree_path"`
	Adapter      string    `json:"adapter"`
	TmuxPaneName string    `json:"tmux_pane_name"`
	CreatedAt    time.Time `json:"created_at"`
}

type Session struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"workspace_id"`
	Adapter     string     `json:"adapter"`
	ContentPath string     `json:"content_path"`
	Status      string     `json:"status"` // "active" | "closed"
	CreatedAt   time.Time  `json:"created_at"`
	ClosedAt    *time.Time `json:"closed_at,omitempty"`
}

type Device struct {
	Name       string    `json:"name"`
	CertSerial string    `json:"cert_serial"`
	IssuedAt   time.Time `json:"issued_at"`
	Revoked    bool      `json:"revoked"`
}

type AdminToken struct {
	TokenHash string    `json:"token_hash"`
	CreatedAt time.Time `json:"created_at"`
	Revoked   bool      `json:"revoked"`
}

type Registry struct {
	Repositories []Repository `json:"repositories"`
	Workspaces   []Workspace  `json:"workspaces"`
	Sessions     []Session    `json:"sessions"`
	Devices      []Device     `json:"devices"`
	AdminTokens  []AdminToken `json:"admin_tokens"`
}
