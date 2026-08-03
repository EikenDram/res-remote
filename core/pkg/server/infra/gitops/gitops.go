package gitops

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"time"

	"github.com/EikenDram/res-remote/core/pkg/server/errorcode"
)

type Client struct{}

func New() *Client { return &Client{} }

func (c *Client) Clone(ctx context.Context, remoteURL, barePath string) error {
	return wrapErr("clone", run(ctx, "", "git", "clone", "--bare", remoteURL, barePath))
}

func (c *Client) CreateWorktree(ctx context.Context, barePath, worktreePath, branch string) error {
	if err := run(ctx, barePath, "git", "worktree", "add", worktreePath, branch); err == nil {
		return nil
	}
	return wrapErr("worktree add", run(ctx, barePath, "git", "worktree", "add", "-b", branch, worktreePath))
}

func (c *Client) RemoveWorktree(ctx context.Context, barePath, worktreePath string) error {
	return wrapErr("worktree remove", run(ctx, barePath, "git", "worktree", "remove", "--force", worktreePath))
}

func (c *Client) Commit(ctx context.Context, path, message string) error {
	if err := run(ctx, path, "git", "add", "-A"); err != nil {
		return wrapErr("add", err)
	}
	return wrapErr("commit", run(ctx, path, "git", "commit", "-m", message))
}

func (c *Client) Push(ctx context.Context, path string) error {
	return wrapErr("push", run(ctx, path, "git", "push"))
}

func (c *Client) Pull(ctx context.Context, path string) error {
	return wrapErr("pull", run(ctx, path, "git", "pull", "--ff-only"))
}

func (c *Client) Rebase(ctx context.Context, path, onto string) error {
	return wrapErr("rebase", run(ctx, path, "git", "rebase", onto))
}

func run(parent context.Context, dir, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if stderr.Len() > 0 {
			return fmt.Errorf("%s: %s", err, stderr.String())
		}
		return err
	}
	return nil
}

func wrapErr(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %s: %w", errorcode.GitFailed, op, err)
}
