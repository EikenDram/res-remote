// Package routes is the localhost HTTP/WS listener the VS Code extension talks to.
package routes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/EikenDram/res-remote/core/pkg/agent/exchange/catchup"
	"github.com/EikenDram/res-remote/core/pkg/agent/exchange/instantread"
	"github.com/EikenDram/res-remote/core/pkg/agent/exchange/submit"
	"github.com/EikenDram/res-remote/core/pkg/agent/model"
	"github.com/EikenDram/res-remote/core/pkg/protocol"
	"github.com/gorilla/websocket"
)

// Version is set at build time via -ldflags "-X github.com/EikenDram/res-remote/core/pkg/agent/routes.Version=x.y.z".
var Version = "dev"

var upgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

// Routes holds a pointer to the live config so add/remove handlers mutate it in place.
type Routes struct {
	cfg     *model.AgentConfig
	cfgPath string
}

func New(cfg *model.AgentConfig, cfgPath string) *Routes {
	return &Routes{cfg: cfg, cfgPath: cfgPath}
}

func (r *Routes) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]string{"version": Version})
	})
	mux.HandleFunc("GET /servers", r.listServers)
	mux.HandleFunc("POST /servers", r.addServer)
	mux.HandleFunc("DELETE /servers/{name}", r.removeServer)

	mux.HandleFunc("GET /servers/{name}/repos", r.listRepos)
	mux.HandleFunc("POST /servers/{name}/repos", r.registerRepo)
	mux.HandleFunc("DELETE /servers/{name}/repos/{id}", r.unregisterRepo)

	mux.HandleFunc("GET /servers/{name}/workspaces", r.listWorkspaces)
	mux.HandleFunc("POST /servers/{name}/workspaces", r.createWorkspace)
	mux.HandleFunc("DELETE /servers/{name}/workspaces/{id}", r.deleteWorkspace)

	mux.HandleFunc("GET /servers/{name}/sessions", r.listSessions)
	mux.HandleFunc("GET /servers/{name}/workspaces/{id}/capture", r.capture)

	mux.HandleFunc("POST /servers/{name}/workspaces/{id}/git/commit", r.gitCommit)
	mux.HandleFunc("POST /servers/{name}/workspaces/{id}/git/push", r.gitPush)
	mux.HandleFunc("POST /servers/{name}/workspaces/{id}/git/pull", r.gitPull)
	mux.HandleFunc("POST /servers/{name}/workspaces/{id}/git/rebase", r.gitRebase)
	mux.HandleFunc("POST /servers/{name}/workspaces/{id}/session/new", r.newSession)

	mux.HandleFunc("POST /servers/{name}/workspaces/{id}/submit", r.submitText)
	mux.HandleFunc("POST /servers/{name}/workspaces/{id}/key", r.sendKey)

	mux.HandleFunc("GET /servers/{name}/sessions/{id}/stream", r.streamSession)

	mux.HandleFunc("GET /servers/{name}/chat", r.chat)
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (r *Routes) serverByName(w http.ResponseWriter, name string) (model.ServerConfig, bool) {
	for _, s := range r.cfg.Servers {
		if s.Name == name {
			return s, true
		}
	}
	writeError(w, http.StatusNotFound, "server not found: "+name)
	return model.ServerConfig{}, false
}

func (r *Routes) saveConfig() error {
	if err := os.MkdirAll(filepath.Dir(r.cfgPath), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(r.cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(r.cfgPath, b, 0600)
}

func decodeBody(req *http.Request, v any) error {
	return json.NewDecoder(req.Body).Decode(v)
}

// --- local config endpoints ---

func (r *Routes) listServers(w http.ResponseWriter, _ *http.Request) {
	type info struct {
		Name  string `json:"name"`
		Addr  string `json:"addr"`
		Error string `json:"error,omitempty"`
	}
	out := make([]info, len(r.cfg.Servers))
	for i, s := range r.cfg.Servers {
		out[i] = info{Name: s.Name, Addr: s.Addr, Error: s.Error}
	}
	writeJSON(w, out)
}

func (r *Routes) addServer(w http.ResponseWriter, req *http.Request) {
	var body model.ServerConfig
	if err := decodeBody(req, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	if body.Name == "" || body.Addr == "" {
		writeError(w, http.StatusBadRequest, "name and addr are required")
		return
	}
	for _, s := range r.cfg.Servers {
		if s.Name == body.Name {
			writeError(w, http.StatusBadRequest, "server already exists: "+body.Name)
			return
		}
	}
	r.cfg.Servers = append(r.cfg.Servers, body)
	if err := r.saveConfig(); err != nil {
		writeError(w, http.StatusInternalServerError, "save config: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (r *Routes) removeServer(w http.ResponseWriter, req *http.Request) {
	name := req.PathValue("name")
	for i, s := range r.cfg.Servers {
		if s.Name == name {
			r.cfg.Servers = append(r.cfg.Servers[:i], r.cfg.Servers[i+1:]...)
			if err := r.saveConfig(); err != nil {
				writeError(w, http.StatusInternalServerError, "save config: "+err.Error())
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	writeError(w, http.StatusNotFound, "server not found: "+name)
}

// --- instantread proxies ---

func (r *Routes) listRepos(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	resp, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{Type: protocol.MsgListRepos})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"repositories": resp.Repositories})
}

func (r *Routes) registerRepo(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	var body struct {
		RemoteURL string `json:"remote_url"`
	}
	if err := decodeBody(req, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	resp, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{
		Type:      protocol.MsgRegisterRepo,
		RemoteURL: body.RemoteURL,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]string{"repository_id": resp.RepositoryID})
}

func (r *Routes) unregisterRepo(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	_, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{
		Type:         protocol.MsgUnregisterRepo,
		RepositoryID: req.PathValue("id"),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (r *Routes) listWorkspaces(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	resp, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{Type: protocol.MsgListWorkspaces})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"workspaces": resp.Workspaces})
}

func (r *Routes) createWorkspace(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	var body struct {
		RepositoryID string `json:"repository_id"`
		Branch       string `json:"branch"`
		Adapter      string `json:"adapter"`
	}
	if err := decodeBody(req, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	resp, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{
		Type:         protocol.MsgCreateWorkspace,
		RepositoryID: body.RepositoryID,
		Branch:       body.Branch,
		Adapter:      body.Adapter,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]string{"workspace_id": resp.WorkspaceID})
}

func (r *Routes) deleteWorkspace(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	_, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{
		Type:        protocol.MsgDeleteWorkspace,
		WorkspaceID: req.PathValue("id"),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (r *Routes) listSessions(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	resp, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{
		Type:        protocol.MsgListSessions,
		WorkspaceID: req.URL.Query().Get("workspace_id"),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"sessions": resp.Sessions})
}

func (r *Routes) capture(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	resp, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{
		Type:        protocol.MsgCapture,
		WorkspaceID: req.PathValue("id"),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]string{"text": resp.Text})
}

func (r *Routes) gitCommit(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	var body struct {
		Message string `json:"message"`
	}
	if err := decodeBody(req, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	_, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{
		Type:        protocol.MsgGitCommit,
		WorkspaceID: req.PathValue("id"),
		Text:        body.Message,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (r *Routes) gitPush(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	_, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{
		Type:        protocol.MsgGitPush,
		WorkspaceID: req.PathValue("id"),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (r *Routes) gitPull(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	_, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{
		Type:        protocol.MsgGitPull,
		WorkspaceID: req.PathValue("id"),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (r *Routes) gitRebase(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	var body struct {
		Branch string `json:"branch"`
	}
	if err := decodeBody(req, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	_, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{
		Type:        protocol.MsgGitRebase,
		WorkspaceID: req.PathValue("id"),
		Branch:      body.Branch,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (r *Routes) newSession(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	_, err := instantread.Do(req.Context(), srv, protocol.ClientMsg{
		Type:        protocol.MsgNewSession,
		WorkspaceID: req.PathValue("id"),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- submit/key with dedup retry ---

func (r *Routes) submitText(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	var body struct {
		Text    string `json:"text"`
		DedupID string `json:"dedup_id"`
	}
	if err := decodeBody(req, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	if err := submit.Run(req.Context(), srv, protocol.ClientMsg{
		Type:        protocol.MsgSubmit,
		WorkspaceID: req.PathValue("id"),
		Text:        body.Text,
		DedupID:     body.DedupID,
	}); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (r *Routes) sendKey(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	var body struct {
		Keys    []string `json:"keys"`
		DedupID string   `json:"dedup_id"`
	}
	if err := decodeBody(req, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	if err := submit.Run(req.Context(), srv, protocol.ClientMsg{
		Type:        protocol.MsgKey,
		WorkspaceID: req.PathValue("id"),
		Keys:        body.Keys,
		DedupID:     body.DedupID,
	}); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- WebSocket catch-up stream ---

func (r *Routes) streamSession(w http.ResponseWriter, req *http.Request) {
	srv, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}
	sessionID := req.PathValue("id")
	offset, _ := strconv.ParseInt(req.URL.Query().Get("offset"), 10, 64)

	wsConn, err := upgrader.Upgrade(w, req, nil)
	if err != nil {
		return
	}
	defer wsConn.Close()

	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()

	// Cancel ctx when the WS client disconnects.
	go func() {
		for {
			if _, _, err := wsConn.NextReader(); err != nil {
				cancel()
				return
			}
		}
	}()

	type frame struct {
		Offset int64  `json:"offset"`
		Line   []byte `json:"line"`
	}

	err = catchup.Run(ctx, srv, sessionID, offset, func(off int64, line []byte) {
		wsConn.WriteJSON(frame{Offset: off, Line: line})
	})

	if err != nil && !errors.Is(err, context.Canceled) {
		wsConn.WriteMessage(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseInternalServerErr, ""))
	} else {
		wsConn.WriteMessage(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
	}
}
