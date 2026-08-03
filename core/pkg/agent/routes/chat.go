package routes

import (
	"net/http"
	"time"
)

// ChatMsg is the shape Vue sends to start/continue a conversation.
type ChatMsg struct {
	Text    string `json:"text"`
	Context string `json:"context,omitempty"`
}

// ChatEvent is streamed back to Vue.
type ChatEvent struct {
	Role    string `json:"role"`             // "assistant"
	Content string `json:"content"`
	Done    bool   `json:"done"`
	Error   string `json:"error,omitempty"`
}

// chat is a dummy WebSocket handler. Replace with real impl later.
func (r *Routes) chat(w http.ResponseWriter, req *http.Request) {
	_, ok := r.serverByName(w, req.PathValue("name"))
	if !ok {
		return
	}

	wsConn, err := upgrader.Upgrade(w, req, nil)
	if err != nil {
		return
	}
	defer wsConn.Close()

	for {
		var msg ChatMsg
		if err := wsConn.ReadJSON(&msg); err != nil {
			return
		}

		// Dummy: echo the message back in two chunks then done.
		chunks := []string{"(dummy) you said: ", msg.Text}
		for _, chunk := range chunks {
			time.Sleep(200 * time.Millisecond)
			if err := wsConn.WriteJSON(ChatEvent{Role: "assistant", Content: chunk}); err != nil {
				return
			}
		}
		if err := wsConn.WriteJSON(ChatEvent{Role: "assistant", Done: true}); err != nil {
			return
		}
	}
}
