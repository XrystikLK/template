package positions

import (
	"sync"

	"github.com/google/uuid"

	"github.com/XrystikLK/template/internal/model"
)

const defaultBufferSize = 32

type CloseReason int

const (
	CloseReasonNone CloseReason = iota
	CloseReasonTripFinished
	CloseReasonSlowClient
	CloseReasonHubClosed
	CloseReasonUnsubscribed
)

type Subscription struct {
	ch     chan model.Position
	mu     sync.Mutex
	reason CloseReason
}

func (s *Subscription) Positions() <-chan model.Position {
	return s.ch
}

func (s *Subscription) CloseReason() CloseReason {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reason
}

func (s *Subscription) setReason(r CloseReason) {
	s.mu.Lock()
	if s.reason == CloseReasonNone {
		s.reason = r
	}
	s.mu.Unlock()
}

type Hub struct {
	mu         sync.Mutex
	bufferSize int
	closed     bool
	subs       map[uuid.UUID]map[*Subscription]struct{}
}

func NewHub(bufferSize int) *Hub {
	if bufferSize <= 0 {
		bufferSize = defaultBufferSize
	}
	return &Hub{
		bufferSize: bufferSize,
		subs:       make(map[uuid.UUID]map[*Subscription]struct{}),
	}
}

func (h *Hub) Subscribe(tripID uuid.UUID) (*Subscription, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	sub := &Subscription{
		ch: make(chan model.Position, h.bufferSize),
	}
	if h.closed {
		sub.setReason(CloseReasonHubClosed)
		close(sub.ch)
		return sub, func() {}
	}

	tripSubs, ok := h.subs[tripID]
	if !ok {
		tripSubs = make(map[*Subscription]struct{})
		h.subs[tripID] = tripSubs
	}
	tripSubs[sub] = struct{}{}

	unsubscribe := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if subs, exists := h.subs[tripID]; exists {
			if _, stillPresent := subs[sub]; stillPresent {
				sub.setReason(CloseReasonUnsubscribed)
				delete(subs, sub)
				close(sub.ch)
			}
			if len(subs) == 0 {
				delete(h.subs, tripID)
			}
		}
	}

	return sub, unsubscribe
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

	for sub := range subs {
		select {
		case sub.ch <- pos:
		default:
			sub.setReason(CloseReasonSlowClient)
			delete(subs, sub)
			close(sub.ch)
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
	for sub := range subs {
		sub.setReason(CloseReasonTripFinished)
		close(sub.ch)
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
		for sub := range subs {
			sub.setReason(CloseReasonHubClosed)
			close(sub.ch)
		}
		delete(h.subs, tripID)
	}
}
