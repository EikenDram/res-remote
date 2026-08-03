// Package tmuxbridge drives tmux via send-keys/pipe-pane rather than
// owning a pty directly, so manual `tmux attach` still works.
package tmuxbridge

import (
	"fmt"
	"os/exec"
)

type Bridge struct {
	session string
	dir     string
}

func New(session, dir string) *Bridge {
	return &Bridge{session: session, dir: dir}
}

func (b *Bridge) Start() error {
	// Kill any leftover session from a previous run.
	exec.Command("tmux", "kill-session", "-t", b.session).Run()

	args := []string{"new-session", "-d", "-s", b.session}
	if b.dir != "" {
		args = append(args, "-c", b.dir)
	}
	if err := exec.Command("tmux", args...).Run(); err != nil {
		return fmt.Errorf("tmux new-session: %w", err)
	}
	if err := exec.Command("tmux", "send-keys", "-t", b.session, "claude", "Enter").Run(); err != nil {
		return fmt.Errorf("tmux send-keys claude: %w", err)
	}
	return nil
}

func (b *Bridge) SendInput(text string) error {
	if err := exec.Command("tmux", "send-keys", "-t", b.session, text, "Enter").Run(); err != nil {
		return fmt.Errorf("tmux send-keys: %w", err)
	}
	return nil
}

func (b *Bridge) SendKeys(keys ...string) error {
	args := append([]string{"send-keys", "-t", b.session}, keys...)
	if err := exec.Command("tmux", args...).Run(); err != nil {
		return fmt.Errorf("tmux send-keys: %w", err)
	}
	return nil
}

func (b *Bridge) Capture() (string, error) {
	out, err := exec.Command("tmux", "capture-pane", "-t", b.session, "-p").Output()
	if err != nil {
		return "", fmt.Errorf("tmux capture-pane: %w", err)
	}
	return string(out), nil
}

func (b *Bridge) Stop() error {
	return exec.Command("tmux", "kill-session", "-t", b.session).Run()
}
