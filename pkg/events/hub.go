package events

import "sync"

// OrderHub is a lightweight in-process pub/sub keyed by checkout token.
// It eliminates 2s DB-polling loops in Checkout SSE streams.
type OrderHub struct {
	mu   sync.RWMutex
	subs map[string]map[chan struct{}]struct{}
}

func NewOrderHub() *OrderHub {
	return &OrderHub{subs: make(map[string]map[chan struct{}]struct{})}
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
