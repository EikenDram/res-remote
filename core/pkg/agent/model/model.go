package model

import (
	"fmt"
	"os"
	"path/filepath"
)

type ServerConfig struct {
	Name     string `json:"name"`
	Addr     string `json:"addr"`
	CertFile string `json:"cert_file"`
	KeyFile  string `json:"key_file"`
	CAFile   string `json:"ca_file"`
	Error    string `json:"error,omitempty"`
}

type AgentConfig struct {
	Servers []ServerConfig `json:"servers"`
	Port    int            `json:"port,omitempty"`
}

func configDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".res-remote"), nil
}

func ConfigPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func LockfilePath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "agent.lock"), nil
}
