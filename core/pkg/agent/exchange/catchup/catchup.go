// Package catchup long-polls the server for streaming session output.
package catchup

import (
	"context"
	"encoding/json"
	"time"

	"github.com/EikenDram/res-remote/core/pkg/agent/model"
	"github.com/EikenDram/res-remote/core/pkg/agent/serverconn"
	"github.com/EikenDram/res-remote/core/pkg/protocol"
	"github.com/quic-go/quic-go"
)

// Run long-polls the server for session output starting at offset.
// onLine is called for each received line in order.
// Returns nil when the session is closed (server sends Offset == -1).
// Retries transparently on connection errors.
func Run(ctx context.Context, cfg model.ServerConfig, sessionID string, offset int64, onLine func(offset int64, line []byte)) error {
	backoff := 500 * time.Millisecond
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		stream, conn, err := serverconn.OpenStream(ctx, cfg, protocol.ClientMsg{
			Type:      protocol.MsgCatchUp,
			SessionID: sessionID,
			Offset:    offset,
		})
		if err != nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
				backoff = nextBackoff(backoff)
			}
			continue
		}

		done, retry := readLoop(ctx, stream, &offset, onLine)
		conn.CloseWithError(0, "")

		if done {
			return nil
		}
		if !retry {
			// ctx cancelled inside readLoop
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
			backoff = nextBackoff(backoff)
		}
	}
}

// readLoop reads streaming ServerMsg values from stream until session ends, ctx is
// cancelled, or an error occurs. Returns done=true when the server signals the
// session is closed (Offset == -1). Returns retry=true when a retryable error
// occurs (connection dropped, server error). Returns retry=false when ctx
// cancelled.
func readLoop(ctx context.Context, stream *quic.Stream, offset *int64, onLine func(int64, []byte)) (done, retry bool) {
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			stream.CancelRead(0)
		case <-stop:
		}
	}()

	dec := json.NewDecoder(stream)
	for {
		var resp protocol.ServerMsg
		if err := dec.Decode(&resp); err != nil {
			return false, ctx.Err() == nil
		}
		if resp.Error != "" {
			return false, true
		}
		if resp.Offset == -1 {
			return true, false
		}
		onLine(resp.Offset, resp.Line)
		*offset = resp.Offset
	}
}

func nextBackoff(d time.Duration) time.Duration {
	d *= 2
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	return d
}
