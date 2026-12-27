package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Hub passes events to every open editor over server-sent events.
type Hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

func NewHub() *Hub { return &Hub{subs: map[chan []byte]struct{}{}} }

// Send never blocks. An editor too slow to keep up is disconnected; it reconnects
// and reloads, which is always correct, unlike silently missing an event.
func (h *Hub) Send(event string, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		return
	}
	msg := fmt.Appendf(nil, "event: %s\ndata: %s\n\n", event, b)
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- msg:
		default:
			delete(h.subs, c)
			close(c)
		}
	}
}

func (h *Hub) serve(w http.ResponseWriter, r *http.Request) {
	c := make(chan []byte, 256)
	h.mu.Lock()
	h.subs[c] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.subs, c)
		h.mu.Unlock()
	}()

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // nginx would hold events back
	fmt.Fprint(w, "event: hello\ndata: {}\n\n")
	_ = rc.Flush()

	beat := time.NewTicker(25 * time.Second)
	defer beat.Stop()
	for {
		var msg []byte
		var ok bool
		select {
		case <-r.Context().Done():
			return
		case <-beat.C:
			msg = []byte(": still here\n\n")
		case msg, ok = <-c:
			if !ok {
				return
			}
		}
		if _, err := w.Write(msg); err != nil || rc.Flush() != nil {
			return
		}
	}
}
