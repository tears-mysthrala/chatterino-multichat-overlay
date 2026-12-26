package overlay

import "sync"

type Hub struct {
	mu           sync.RWMutex
	historyLimit int
	history      map[string]*panelHistory
	subscribers  map[string]map[chan Message]struct{}
}

func NewHub(historyLimit int) *Hub {
	return &Hub{historyLimit: historyLimit, history: map[string]*panelHistory{}, subscribers: map[string]map[chan Message]struct{}{}}
}

type messageKey struct{ platform, id string }

// The hub lock protects both the replay window and its ID index.
type panelHistory struct {
	messages []Message
	oldest   int
	seen     map[messageKey]struct{}
}

func (p *panelHistory) add(m Message, limit int) bool {
	if limit <= 0 {
		return true
	}
	key := messageKey{m.Platform, m.ID}
	if m.ID != "" {
		if _, duplicate := p.seen[key]; duplicate {
			return false
		}
		if p.seen == nil {
			p.seen = make(map[messageKey]struct{})
		}
		p.seen[key] = struct{}{}
	}
	if len(p.messages) < limit {
		p.messages = append(p.messages, m)
	} else {
		old := &p.messages[p.oldest]
		if old.ID != "" {
			delete(p.seen, messageKey{old.Platform, old.ID})
		}
		*old = m
		p.oldest = (p.oldest + 1) % limit
	}
	return true
}

func (p *panelHistory) replay() []Message {
	if p == nil || len(p.messages) == 0 {
		return nil
	}
	out := make([]Message, 0, len(p.messages))
	out = append(out, p.messages[p.oldest:]...)
	return append(out, p.messages[:p.oldest]...)
}

func (h *Hub) Publish(message Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	history := h.history[message.Panel]
	if history == nil {
		history = &panelHistory{}
		h.history[message.Panel] = history
	}
	if !history.add(message, h.historyLimit) {
		return
	}
	for subscriber := range h.subscribers[message.Panel] {
		select {
		case subscriber <- message:
		default:
		}
	}
}

func (h *Hub) Subscribe(panel string) (<-chan Message, []Message, func()) {
	channel := make(chan Message, 32)
	h.mu.Lock()
	if h.subscribers[panel] == nil {
		h.subscribers[panel] = map[chan Message]struct{}{}
	}
	h.subscribers[panel][channel] = struct{}{}
	history := h.history[panel].replay()
	h.mu.Unlock()
	return channel, history, func() {
		h.mu.Lock()
		delete(h.subscribers[panel], channel)
		close(channel)
		h.mu.Unlock()
	}
}

func (h *Hub) Stats() (panels, subscribers, messages int) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	panels = len(h.history)
	for _, history := range h.history {
		messages += len(history.messages)
	}
	for _, panelSubscribers := range h.subscribers {
		subscribers += len(panelSubscribers)
	}
	return
}

func (h *Hub) Snapshot() map[string][]Message {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[string][]Message, len(h.history))
	for panel, history := range h.history {
		out[panel] = history.replay()
	}
	return out
}

func (h *Hub) Restore(snapshot map[string][]Message) {
	for panel, history := range snapshot {
		if !ValidPanel(panel) {
			continue
		}
		for _, message := range history {
			if message.Validate() == nil && message.Panel == panel {
				h.Publish(message)
			}
		}
	}
}
