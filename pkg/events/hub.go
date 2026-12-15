package events

import "sync"

// OrderHub is a lightweight in-process pub/sub keyed by checkout token.
// It eliminates 2s DB-polling loops in Checkout SSE streams.
type OrderHub struct {
	mu     sync.RWMutex
	subs   map[string]map[chan struct{}]struct{}
	done   chan struct{}
	closed bool
}

func NewOrderHub() *OrderHub {
	return &OrderHub{
		subs: make(map[string]map[chan struct{}]struct{}),
		done: make(chan struct{}),
	}
}

// Done returns a channel that is closed when Close() is called, allowing SSE handlers to exit cleanly on shutdown.
func (h *OrderHub) Done() <-chan struct{} {
	if h == nil {
		return nil
	}
	return h.done
}

// Close signals all active SSE subscribers to terminate cleanly. Safe to call multiple times.
func (h *OrderHub) Close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	if !h.closed {
		h.closed = true
		close(h.done)
	}
	h.mu.Unlock()
}

// Subscribe returns a buffered notification channel and an unsubscribe cleanup function.
func (h *OrderHub) Subscribe(checkoutToken string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	if h == nil || checkoutToken == "" {
		return ch, func() {}
	}
	h.mu.Lock()
	set := h.subs[checkoutToken]
	if set == nil {
		set = make(map[chan struct{}]struct{})
		h.subs[checkoutToken] = set
	}
	set[ch] = struct{}{}
	h.mu.Unlock()

	return ch, func() {
		h.mu.Lock()
		if set := h.subs[checkoutToken]; set != nil {
			delete(set, ch)
			if len(set) == 0 {
				delete(h.subs, checkoutToken)
			}
		}
		h.mu.Unlock()
	}
}

// Publish notifies all active SSE listeners for checkoutToken without blocking.
func (h *OrderHub) Publish(checkoutToken string) {
	if h == nil || checkoutToken == "" {
		return
	}
	h.mu.RLock()
	set := h.subs[checkoutToken]
	for ch := range set {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	h.mu.RUnlock()
}
