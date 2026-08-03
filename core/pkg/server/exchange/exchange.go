package exchange

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"github.com/EikenDram/res-remote/core/pkg/protocol"
	"github.com/EikenDram/res-remote/core/pkg/server/app"
	"github.com/quic-go/quic-go"
)

func Serve(ctx context.Context, ln *quic.Listener, a *app.App, verbose bool) {
	for {
		conn, err := ln.Accept(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("accept: %v", err)
			continue
		}
		log.Printf("connect: %s", conn.RemoteAddr())
		go handleConn(ctx, conn, a, verbose)
	}
}

func handleConn(ctx context.Context, conn *quic.Conn, a *app.App, verbose bool) {
	remote := conn.RemoteAddr().String()
	defer func() {
		log.Printf("disconnect: %s", remote)
		conn.CloseWithError(0, "done")
	}()

	stream, err := conn.AcceptStream(ctx)
	if err != nil {
		log.Printf("[%s] accept stream: %v", remote, err)
		return
	}
	defer stream.Close()

	var req protocol.ClientMsg
	if err := json.NewDecoder(stream).Decode(&req); err != nil {
		log.Printf("[%s] decode error: %v", remote, err)
		writeErr(stream, fmt.Sprintf("decode: %v", err))
		return
	}
	if verbose {
		log.Printf("[%s] msg type=%q workspace=%q session=%q dedup=%q", remote, req.Type, req.WorkspaceID, req.SessionID, req.DedupID)
	}

	if req.Type == protocol.MsgCatchUp {
		handleCatchUp(ctx, stream, a, req, remote, verbose)
	} else {
		resp := a.HandleMsg(ctx, req)
		writeMsg(stream, resp)
	}

	io.Copy(io.Discard, stream)
}

// handleCatchUp streams content lines from the session's backing file starting
// at req.Offset. For active sessions it long-polls; for closed sessions it
// reads to EOF then sends a terminal message with Offset=-1.
func handleCatchUp(ctx context.Context, stream *quic.Stream, a *app.App, req protocol.ClientMsg, remote string, verbose bool) {
	if req.SessionID == "" {
		writeErr(stream, "catchup requires session_id")
		return
	}

	session := a.SessionByID(req.SessionID)
	if session == nil {
		writeErr(stream, fmt.Sprintf("session not found: %s", req.SessionID))
		return
	}

	f, err := os.Open(session.ContentPath)
	if err != nil {
		writeErr(stream, fmt.Sprintf("open session content: %v", err))
		return
	}
	defer f.Close()

	w := bufio.NewWriter(stream)
	offset := req.Offset
	r := bufio.NewReaderSize(f, 1<<20)

	for {
		line, err := r.ReadString('\n')
		if len(line) > 0 {
			if line[len(line)-1] == '\n' {
				// complete line — emit it
				content := []byte(line[:len(line)-1])
				offset += int64(len(line))
				msg := protocol.ServerMsg{
					Type:   protocol.MsgCatchUp,
					Offset: offset,
					Line:   content,
				}
				b, _ := json.Marshal(msg)
				w.Write(b)
				w.WriteByte('\n')
				if err := w.Flush(); err != nil {
					log.Printf("[%s] catchup flush: %v", remote, err)
					return
				}
				if verbose {
					log.Printf("[%s] catchup session=%s offset=%d len=%d", remote, req.SessionID, offset, len(content))
				}
				continue
			}
			// partial line at EOF — seek back and reset reader
			offset -= int64(len(line)) // not yet emitted
			if _, serr := f.Seek(offset, io.SeekStart); serr != nil {
				return
			}
			r.Reset(f)
		}

		if err == io.EOF {
			// re-fetch status in case it changed since we started
			s := a.SessionByID(req.SessionID)
			if s != nil && s.Status == "closed" {
				// signal EOF to client
				writeMsg(stream, protocol.ServerMsg{Type: protocol.MsgCatchUp, Offset: -1})
				return
			}
			// active session — wait for more content
			select {
			case <-ctx.Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
		} else if err != nil {
			log.Printf("[%s] catchup read: %v", remote, err)
			return
		}
	}
}

func writeMsg(stream *quic.Stream, msg protocol.ServerMsg) {
	b, _ := json.Marshal(msg)
	b = append(b, '\n')
	stream.Write(b)
}

func writeErr(stream *quic.Stream, errStr string) {
	log.Printf("error: %s", errStr)
	writeMsg(stream, protocol.ServerMsg{Error: errStr})
}
