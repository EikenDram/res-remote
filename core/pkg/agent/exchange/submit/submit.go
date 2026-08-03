// Package submit retries a MsgSubmit or MsgKey until the server acks.
package submit

import (
	"context"
	"time"

	"github.com/EikenDram/res-remote/core/pkg/agent/exchange/instantread"
	"github.com/EikenDram/res-remote/core/pkg/agent/model"
	"github.com/EikenDram/res-remote/core/pkg/protocol"
)

// Run sends req repeatedly until the server acks or ctx is cancelled.
// req.DedupID must be set by the caller and must not change across retries.
func Run(ctx context.Context, cfg model.ServerConfig, req protocol.ClientMsg) error {
	backoff := 500 * time.Millisecond
	for {
		resp, err := instantread.Do(ctx, cfg, req)
		if err == nil && resp.Error == "" {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}
