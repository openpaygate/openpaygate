package order

import (
	"context"
	"sync"
	"time"
)

type lockEntry struct {
	ch   chan struct{}
	refs int
}

// MemoryLocker implements domain.Locker with context cancellation support and automatic key eviction.
type MemoryLocker struct {
	mu    sync.Mutex
	locks map[string]*lockEntry
}

func NewMemoryLocker() *MemoryLocker {
	return &MemoryLocker{locks: make(map[string]*lockEntry)}
}

func (l *MemoryLocker) Acquire(ctx context.Context, key string, ttl time.Duration) (func(), error) {
	l.mu.Lock()
	e, ok := l.locks[key]
	if !ok {
		e = &lockEntry{ch: make(chan struct{}, 1)}
		l.locks[key] = e
	}
	e.refs++
	l.mu.Unlock()

	var timer *time.Timer
	var timeoutCh <-chan time.Time
	if ttl > 0 {
		timer = time.NewTimer(ttl)
		timeoutCh = timer.C
		defer timer.Stop()
	}

	select {
	case e.ch <- struct{}{}:
		var once sync.Once
		return func() {
			once.Do(func() {
				<-e.ch
				l.releaseRef(key, e)
			})
		}, nil
	case <-ctx.Done():
		l.releaseRef(key, e)
		return nil, ctx.Err()
	case <-timeoutCh:
		l.releaseRef(key, e)
		return nil, context.DeadlineExceeded
	}
}

func (l *MemoryLocker) releaseRef(key string, e *lockEntry) {
	l.mu.Lock()
	e.refs--
	if e.refs <= 0 && l.locks[key] == e {
		delete(l.locks, key)
	}
	l.mu.Unlock()
}
