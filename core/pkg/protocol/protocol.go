package protocol

import "github.com/EikenDram/res-remote/core/pkg/server/model"

type MsgType string

const (
	// existing
	MsgCatchUp     MsgType = "catchup"
	MsgSubmit      MsgType = "submit"
	MsgKey         MsgType = "key"
	MsgInstantRead MsgType = "instantread"
	MsgCapture     MsgType = "capture"

	// instant reads (no dedup needed)
	MsgListRepos      MsgType = "list_repos"
	MsgListWorkspaces MsgType = "list_workspaces"
	MsgListSessions   MsgType = "list_sessions"
	MsgListDevices    MsgType = "list_devices"

	MsgVersion MsgType = "version"

	// mutations (carry DedupID)
	MsgRegisterRepo    MsgType = "register_repo"
	MsgUnregisterRepo  MsgType = "unregister_repo"
	MsgCreateWorkspace MsgType = "create_workspace"
	MsgDeleteWorkspace MsgType = "delete_workspace"
	MsgNewSession      MsgType = "new_session"
	MsgGitCommit       MsgType = "git_commit"
	MsgGitPush         MsgType = "git_push"
	MsgGitPull         MsgType = "git_pull"
	MsgGitRebase       MsgType = "git_rebase"
	MsgRevokeDevice    MsgType = "revoke_device"
)

// ClientMsg is sent by the client at the start of each QUIC stream.
type ClientMsg struct {
	Type         MsgType  `json:"type"`
	DedupID      string   `json:"dedup_id,omitempty"`
	Offset       int64    `json:"offset,omitempty"`
	Text         string   `json:"text,omitempty"`          // submit: prompt; git_commit: message
	Keys         []string `json:"keys,omitempty"`
	RepositoryID string   `json:"repository_id,omitempty"` // create_workspace, unregister_repo
	WorkspaceID  string   `json:"workspace_id,omitempty"`
	SessionID    string   `json:"session_id,omitempty"`
	RemoteURL    string   `json:"remote_url,omitempty"`    // register_repo
	Branch       string   `json:"branch,omitempty"`        // create_workspace / git_rebase onto
	Adapter      string   `json:"adapter,omitempty"`       // create_workspace; defaults to "claude"
	DeviceName   string   `json:"device_name,omitempty"`   // revoke_device
}

// ServerMsg is streamed back by the server on the same QUIC stream.
type ServerMsg struct {
	Type         MsgType             `json:"type"`
	Version      string              `json:"version,omitempty"`
	Offset       int64               `json:"offset,omitempty"`
	Line         []byte              `json:"line,omitempty"`          // catchup: raw JSONL line
	Text         string              `json:"text,omitempty"`          // capture: raw tmux pane text
	Error        string              `json:"error,omitempty"`
	RepositoryID string              `json:"repository_id,omitempty"` // register_repo response
	WorkspaceID  string              `json:"workspace_id,omitempty"`  // create_workspace response
	Repositories []model.Repository  `json:"repositories,omitempty"`
	Workspaces   []model.Workspace   `json:"workspaces,omitempty"`
	Sessions     []model.Session     `json:"sessions,omitempty"`
	Devices      []model.Device      `json:"devices,omitempty"`
}
