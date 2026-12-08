package positions

import (
	"sync"

	"github.com/google/uuid"

	"github.com/XrystikLK/template/internal/model"
)

const defaultBufferSize = 32

type Hub struct {
	mu         sync.Mutex
	bufferSize int
	closed     bool
	subs       map[uuid.UUID]map[chan model.Position]struct{}
}

func NewHub(bufferSize int) *Hub {
	if bufferSize <= 0 {
		bufferSize = defaultBufferSize
	}
	return &Hub{
		bufferSize: bufferSize,
		subs:       make(map[uuid.UUID]map[chan model.Position]struct{}),
	}
}

func (h *Hub) Subscribe(tripID uuid.UUID) (<-chan model.Position, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	ch := make(chan model.Position, h.bufferSize)
	if h.closed {
		close(ch)
		return ch, func() {}
	}

	tripSubs, ok := h.subs[tripID]
	if !ok {
		tripSubs = make(map[chan model.Position]struct{})
		h.subs[tripID] = tripSubs
	}
	tripSubs[ch] = struct{}{}

	unsubscribe := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if subs, exists := h.subs[tripID]; exists {
			if _, stillPresent := subs[ch]; stillPresent {
				delete(subs, ch)
				close(ch)
			}
			if len(subs) == 0 {
				delete(h.subs, tripID)
			}
		}
	}

	return ch, unsubscribe
}

func (h *Hub) Publish(pos model.Position) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return
	}

	subs, ok := h.subs[pos.TripID]
	if !ok {
		return
	}

	for ch := range subs {
		select {
		case ch <- pos:
		default:
			delete(subs, ch)
			close(ch)
		}
	}
	if len(subs) == 0 {
		delete(h.subs, pos.TripID)
	}
}

func (h *Hub) CloseTrip(tripID uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()

	subs, ok := h.subs[tripID]
	if !ok {
		return
	}
	for ch := range subs {
		close(ch)
	}
	delete(h.subs, tripID)
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return
	}
	h.closed = true
	for tripID, subs := range h.subs {
		for ch := range subs {
			close(ch)
		}
		delete(h.subs, tripID)
	}
}
