// Package instantread implements one-shot request/response calls over QUIC.
package instantread

import (
	"context"
	"errors"

	"github.com/EikenDram/res-remote/core/pkg/agent/model"
	"github.com/EikenDram/res-remote/core/pkg/agent/serverconn"
	"github.com/EikenDram/res-remote/core/pkg/protocol"
)

// Do sends req and reads one response. Returns the response and a non-nil error
// if the response carries an error string or the dial/read fails.
func Do(ctx context.Context, cfg model.ServerConfig, req protocol.ClientMsg) (protocol.ServerMsg, error) {
	stream, conn, err := serverconn.OpenStream(ctx, cfg, req)
	if err != nil {
		return protocol.ServerMsg{}, err
	}
	defer conn.CloseWithError(0, "")
	defer stream.Close()

	resp, err := serverconn.ReadOne(stream)
	if err != nil {
		return resp, err
	}
	if resp.Error != "" {
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}
