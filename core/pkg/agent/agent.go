// Package agent is the local-agent core: Start/Stop as a library, with no
// assumption it owns main() or a whole OS process — the same code is
// wrapped by cmd/res-remote-agent (desktop) and mobile/agentbind (Android).
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/EikenDram/res-remote/core/pkg/agent/model"
	"github.com/EikenDram/res-remote/core/pkg/agent/routes"
	"github.com/EikenDram/res-remote/core/pkg/agent/serverconn"
)

type Agent struct {
	srv      *http.Server
	lockPath string
	once     sync.Once
}

type lockfileData struct {
	PID  int `json:"pid"`
	Port int `json:"port"`
}

// Start binds the agent HTTP listener, writes the lockfile, and begins serving.
// The context is used to shut down automatically on cancellation.
func Start(ctx context.Context, cfg model.AgentConfig) (*Agent, error) {
	cfgPath, err := model.ConfigPath()
	if err != nil {
		return nil, err
	}
	lockPath, err := model.LockfilePath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(lockPath), 0700); err != nil {
		return nil, fmt.Errorf("create config dir: %w", err)
	}

	addr := fmt.Sprintf("127.0.0.1:%d", cfg.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	mux := http.NewServeMux()
	routes.New(&cfg, cfgPath).Register(mux)

	srv := &http.Server{
		Handler: mux,
		BaseContext: func(net.Listener) context.Context {
			return ctx
		},
	}

	lock := lockfileData{PID: os.Getpid(), Port: port}
	b, _ := json.Marshal(lock)
	if err := os.WriteFile(lockPath, b, 0600); err != nil {
		ln.Close()
		return nil, fmt.Errorf("write lockfile: %w", err)
	}

	a := &Agent{srv: srv, lockPath: lockPath}

	go srv.Serve(ln)
	go func() {
		for i := range cfg.Servers {
			if err := serverconn.CheckVersion(ctx, cfg.Servers[i]); err != nil {
				log.Printf("server %s: %v", cfg.Servers[i].Name, err)
				cfg.Servers[i].Error = err.Error()
			}
		}
	}()
	go func() {
		<-ctx.Done()
		a.Stop()
	}()

	return a, nil
}

// Stop gracefully shuts down the HTTP server and removes the lockfile.
func (a *Agent) Stop() {
	a.once.Do(func() {
		a.srv.Shutdown(context.Background())
		os.Remove(a.lockPath)
	})
}
