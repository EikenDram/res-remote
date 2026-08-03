package adapters

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Adapter interface {
	LaunchCommand() []string
	MatchStatus(line []byte) string // returns "idle"/"running"/"needs-attention", or "" if no match
}

type adapterConfig struct {
	Name          string    `json:"name"`
	LaunchCommand []string  `json:"launch_command"`
	Patterns      []pattern `json:"patterns"`
}

type pattern struct {
	Regex  string `json:"regex"`
	Status string `json:"status"`
}

type fileAdapter struct {
	cfg  adapterConfig
	pats []*regexp.Regexp
}

func (a *fileAdapter) LaunchCommand() []string { return a.cfg.LaunchCommand }

func (a *fileAdapter) MatchStatus(line []byte) string {
	for i, re := range a.pats {
		if re.Match(line) {
			return a.cfg.Patterns[i].Status
		}
	}
	return ""
}

type Registry struct {
	m map[string]Adapter
}

func LoadDir(dir string) (*Registry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("adapters dir %q: %w", dir, err)
	}
	r := &Registry{m: make(map[string]Adapter)}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		var cfg adapterConfig
		if err := json.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		pats := make([]*regexp.Regexp, len(cfg.Patterns))
		for i, p := range cfg.Patterns {
			re, err := regexp.Compile(p.Regex)
			if err != nil {
				return nil, fmt.Errorf("%s pattern %d: %w", path, i, err)
			}
			pats[i] = re
		}
		r.m[cfg.Name] = &fileAdapter{cfg: cfg, pats: pats}
	}
	return r, nil
}

func (r *Registry) Get(name string) (Adapter, bool) {
	a, ok := r.m[name]
	return a, ok
}
