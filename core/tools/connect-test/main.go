// connect-test dials the res-remote server using a client bundle and sends
// a request to verify the connection is working.
//
// Usage: go run ./tools/connect-test --bundle ./clients/myphone/myphone.bundle --addr host:7777
package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/EikenDram/res-remote/core/pkg/protocol"
	"github.com/EikenDram/res-remote/core/pkg/transport"
)

type stringsFlag []string

func (f *stringsFlag) String() string     { return strings.Join(*f, ",") }
func (f *stringsFlag) Set(v string) error { *f = append(*f, v); return nil }

func main() {
	addr   := flag.String("addr", "eikendram.duckdns.org:7777", "server address")
	bundle := flag.String("bundle", "", "path to .bundle file from 'res-remote client'")

	// existing ops
	submit  := flag.String("submit", "", "send text to tmux and exit")
	capture := flag.Bool("capture", false, "capture tmux pane and print it")
	var keys stringsFlag
	flag.Var(&keys, "key", "tmux key name to send (repeatable)")

	// workspace context for submit/capture/key/git ops
	workspace := flag.String("workspace", "", "workspace ID")

	// list ops
	listWorkspaces := flag.Bool("list-workspaces", false, "list workspaces")
	listSessions   := flag.Bool("list-sessions", false, "list sessions (filtered by --workspace if set)")
	listDevices    := flag.Bool("list-devices", false, "list devices")

	// workspace mutations
	createWorkspace := flag.String("create-workspace", "", "create workspace at this path")
	branch          := flag.String("branch", "", "branch for --create-workspace")
	deleteWorkspace := flag.Bool("delete-workspace", false, "delete --workspace")
	newSession      := flag.Bool("new-session", false, "open new session in --workspace")

	// git ops
	gitCommit := flag.String("git-commit", "", "commit all changes with this message (requires --workspace)")
	gitPush   := flag.Bool("git-push", false, "git push (requires --workspace)")
	gitPull   := flag.Bool("git-pull", false, "git pull --ff-only (requires --workspace)")
	gitRebase := flag.String("git-rebase", "", "git rebase <onto> (requires --workspace)")

	flag.Parse()

	if *bundle == "" {
		log.Fatal("--bundle is required")
	}

	tmp, err := os.MkdirTemp("", "connect-test-*")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmp)

	if err := extractBundle(*bundle, tmp); err != nil {
		log.Fatalf("extract bundle: %v", err)
	}

	var certFile, keyFile string
	entries, _ := os.ReadDir(tmp)
	for _, e := range entries {
		name := e.Name()
		if name == "ca.crt" {
			continue
		}
		if filepath.Ext(name) == ".crt" {
			base := name[:len(name)-4]
			certFile = filepath.Join(tmp, name)
			keyFile = filepath.Join(tmp, base+".key")
		}
	}
	caFile := filepath.Join(tmp, "ca.crt")

	fmt.Printf("dialing %s...\n", *addr)
	conn, err := transport.Dial(context.Background(), *addr, certFile, keyFile, caFile)
	if err != nil {
		log.Fatalf("dial: %v", err)
	}
	defer conn.CloseWithError(0, "done")

	var req protocol.ClientMsg
	switch {
	case *submit != "":
		req = protocol.ClientMsg{Type: protocol.MsgSubmit, WorkspaceID: *workspace, Text: *submit}
	case len(keys) > 0:
		req = protocol.ClientMsg{Type: protocol.MsgKey, WorkspaceID: *workspace, Keys: []string(keys)}
	case *capture:
		req = protocol.ClientMsg{Type: protocol.MsgCapture, WorkspaceID: *workspace}
	case *listWorkspaces:
		req = protocol.ClientMsg{Type: protocol.MsgListWorkspaces}
	case *listSessions:
		req = protocol.ClientMsg{Type: protocol.MsgListSessions, WorkspaceID: *workspace}
	case *listDevices:
		req = protocol.ClientMsg{Type: protocol.MsgListDevices}
	case *createWorkspace != "":
		req = protocol.ClientMsg{Type: protocol.MsgCreateWorkspace, RemoteURL: *createWorkspace, Branch: *branch, DedupID: dedupID()}
	case *deleteWorkspace:
		req = protocol.ClientMsg{Type: protocol.MsgDeleteWorkspace, WorkspaceID: *workspace, DedupID: dedupID()}
	case *newSession:
		req = protocol.ClientMsg{Type: protocol.MsgNewSession, WorkspaceID: *workspace, DedupID: dedupID()}
	case *gitCommit != "":
		req = protocol.ClientMsg{Type: protocol.MsgGitCommit, WorkspaceID: *workspace, Text: *gitCommit, DedupID: dedupID()}
	case *gitPush:
		req = protocol.ClientMsg{Type: protocol.MsgGitPush, WorkspaceID: *workspace, DedupID: dedupID()}
	case *gitPull:
		req = protocol.ClientMsg{Type: protocol.MsgGitPull, WorkspaceID: *workspace, DedupID: dedupID()}
	case *gitRebase != "":
		req = protocol.ClientMsg{Type: protocol.MsgGitRebase, WorkspaceID: *workspace, Branch: *gitRebase, DedupID: dedupID()}
	default:
		req = protocol.ClientMsg{Type: protocol.MsgInstantRead}
	}

	stream, err := conn.OpenStream()
	if err != nil {
		log.Fatalf("open stream: %v", err)
	}
	defer stream.Close()

	if err := json.NewEncoder(stream).Encode(req); err != nil {
		log.Fatalf("send: %v", err)
	}

	var resp protocol.ServerMsg
	if err := json.NewDecoder(stream).Decode(&resp); err != nil {
		log.Fatalf("recv: %v", err)
	}

	if resp.Error != "" {
		log.Fatalf("server error: %s", resp.Error)
	}

	switch req.Type {
	case protocol.MsgCapture:
		fmt.Print(resp.Text)
	case protocol.MsgListWorkspaces:
		printJSON(resp.Workspaces)
	case protocol.MsgListSessions:
		printJSON(resp.Sessions)
	case protocol.MsgListDevices:
		printJSON(resp.Devices)
	case protocol.MsgCreateWorkspace:
		fmt.Printf("created workspace: %s\n", resp.WorkspaceID)
	default:
		fmt.Printf("ok: type=%q\n", resp.Type)
	}
}

func dedupID() string {
	return fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

func extractBundle(bundlePath, destDir string) error {
	f, err := os.Open(bundlePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		out, err := os.OpenFile(filepath.Join(destDir, hdr.Name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, tr)
		out.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}
