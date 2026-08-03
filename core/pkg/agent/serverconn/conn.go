// Package serverconn dials a fresh QUIC connection and opens one stream per call.
package serverconn

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/EikenDram/res-remote/core/pkg/agent/model"
	"github.com/EikenDram/res-remote/core/pkg/protocol"
	"github.com/EikenDram/res-remote/core/pkg/transport"
	"github.com/quic-go/quic-go"
)

const ServerMinVersion = "v0.1.0"

// OpenStream dials a fresh QUIC connection, opens one stream, and writes req.
// Caller must close both stream and conn when done.
func OpenStream(ctx context.Context, cfg model.ServerConfig, req protocol.ClientMsg) (*quic.Stream, *quic.Conn, error) {
	conn, err := transport.Dial(ctx, cfg.Addr, cfg.CertFile, cfg.KeyFile, cfg.CAFile)
	if err != nil {
		return nil, nil, fmt.Errorf("dial: %w", err)
	}
	s, err := conn.OpenStreamSync(ctx)
	if err != nil {
		conn.CloseWithError(0, "")
		return nil, nil, fmt.Errorf("open stream: %w", err)
	}
	b, err := json.Marshal(req)
	if err != nil {
		s.Close()
		conn.CloseWithError(0, "")
		return nil, nil, fmt.Errorf("marshal: %w", err)
	}
	if _, err = s.Write(append(b, '\n')); err != nil {
		s.Close()
		conn.CloseWithError(0, "")
		return nil, nil, fmt.Errorf("write: %w", err)
	}
	return s, conn, nil
}

// ReadOne reads a single JSON ServerMsg from stream.
func ReadOne(stream *quic.Stream) (protocol.ServerMsg, error) {
	var msg protocol.ServerMsg
	return msg, json.NewDecoder(stream).Decode(&msg)
}

// CheckVersion dials the server, requests its version, and returns an error if
// the server version is incompatible with ServerMinVersion (^major.minor).
func CheckVersion(ctx context.Context, cfg model.ServerConfig) error {
	stream, conn, err := OpenStream(ctx, cfg, protocol.ClientMsg{Type: protocol.MsgVersion})
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.CloseWithError(0, "")
	defer stream.Close()

	resp, err := ReadOne(stream)
	if err != nil {
		return fmt.Errorf("read version: %w", err)
	}
	if resp.Error != "" {
		return fmt.Errorf("%s", resp.Error)
	}

	if !semverCompat(ServerMinVersion, resp.Version) {
		return fmt.Errorf("server version mismatch: got %s, need ^%s", resp.Version, ServerMinVersion)
	}
	return nil
}

// semverCompat reports whether got satisfies ^need: same major, got minor ≥ need minor.
func semverCompat(need, got string) bool {
	n := parseSemver(need)
	g := parseSemver(got)
	if n == nil || g == nil {
		return false
	}
	return n[0] == g[0] && g[1] >= n[1]
}

func parseSemver(v string) []int {
	v = strings.TrimPrefix(v, "v")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 3 {
		return nil
	}
	result := make([]int, 3)
	for i := range result {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return nil
		}
		result[i] = n
	}
	return result
}
