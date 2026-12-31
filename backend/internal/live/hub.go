// Package live sends server-sent events (SSE) to the browsers that have a topic open: only a short
// note ("new message 123", "deleted 45"), after which the browser fetches what changed.
package live

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// Event is one note to a topic's subscribers.
type Event struct {
	Type string  `json:"-"`             // "new", "deleted", "changed" or "closed"
	ID   int64   `json:"id,omitempty"`  // newest message id ("new")
	IDs  []int64 `json:"ids,omitempty"` // removed message ids ("deleted")
}

type sub struct {
	topic  int64
	ip     netip.Addr
	ch     chan Event
	closed chan struct{}
	once   sync.Once
	start  time.Time
}

func (s *sub) close() { s.once.Do(func() { close(s.closed) }) }

// Hub keeps the open connections, per topic and per IP.
type Hub struct {
	mu       sync.Mutex // guards everything below
	ping     time.Duration
	maxPerIP int
	topics   map[int64]map[*sub]struct{}
	byIP     map[netip.Addr][]*sub
}

func NewHub(ping time.Duration, maxPerIP int) *Hub {
	return &Hub{ping: ping, maxPerIP: maxPerIP, topics: map[int64]map[*sub]struct{}{}, byIP: map[netip.Addr][]*sub{}}
}

// SetLimits changes the ping interval (for new connections) and the per-IP connection limit.
func (h *Hub) SetLimits(ping time.Duration, maxPerIP int) {
	h.mu.Lock()
	h.ping, h.maxPerIP = ping, maxPerIP
	h.mu.Unlock()
}

// Publish sends ev to everyone watching the topic. A subscriber whose buffer is full misses it; it
// catches up at its next fetch, so nothing is lost.
func (h *Hub) Publish(topic int64, ev Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.topics[topic] {
		select {
		case s.ch <- ev:
		default:
		}
	}
}

// Count is the number of open connections (admin overview).
func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, subs := range h.byIP {
		n += len(subs)
	}
	return n
}

func (h *Hub) add(s *sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.topics[s.topic] == nil {
		h.topics[s.topic] = map[*sub]struct{}{}
	}
	h.topics[s.topic][s] = struct{}{}
	list := append(h.byIP[s.ip], s)
	for len(list) > h.maxPerIP { // too many from this IP: close the oldest
		list[0].close()
		list = list[1:]
	}
	h.byIP[s.ip] = list
}

func (h *Hub) remove(s *sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.topics[s.topic], s)
	if len(h.topics[s.topic]) == 0 {
		delete(h.topics, s.topic)
	}
	list := h.byIP[s.ip]
	for i, x := range list {
		if x == s {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(h.byIP, s.ip)
	} else {
		h.byIP[s.ip] = list
	}
}

// Serve streams events for topic until the browser goes away, the server shuts down, or this
// connection is pushed out by newer ones from the same IP.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request, topic int64, ip netip.Addr, latestID int64) {
	rc := http.NewResponseController(w)
	rc.SetWriteDeadline(time.Time{}) // long-lived: no write timeout
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no") // tells nginx not to buffer
	w.WriteHeader(http.StatusOK)

	s := &sub{topic: topic, ip: ip, ch: make(chan Event, 16), closed: make(chan struct{}), start: time.Now()}
	h.add(s)
	defer h.remove(s)

	// First message: the retry delay and the newest id, so the browser knows whether it missed anything.
	fmt.Fprintf(w, "retry: 5000\nevent: hello\ndata: {\"id\":%d}\n\n", latestID)
	if rc.Flush() != nil {
		return
	}
	h.mu.Lock()
	ping := h.ping
	h.mu.Unlock()
	ticker := time.NewTicker(ping)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.closed:
			return
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		case ev := <-s.ch:
			data, _ := json.Marshal(ev)
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data); err != nil || rc.Flush() != nil {
				return
			}
			if ev.Type == "closed" {
				return
			}
		}
	}
}

// CloseAll ends every open connection (server shutdown).
func (h *Hub) CloseAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, subs := range h.byIP {
		for _, s := range subs {
			s.close()
		}
	}
}
