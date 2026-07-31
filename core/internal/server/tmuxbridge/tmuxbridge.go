// Package tmuxbridge drives tmux via send-keys/pipe-pane rather than
// owning a pty directly, so manual `tmux attach` still works.
package tmuxbridge
