package pathfinder

import "sync"

// keptPool holds up to limit values across garbage collections, which sync.Pool does not: in a crowded run the
// collector runs several times a second, so a sync.Pool was empty again for nearly every search, and each search
// allocated and zeroed its multi-megabyte tables anew.
type keptPool[T any] struct {
	mu    sync.Mutex
	items []*T
	limit int
	fresh func() *T
}

func (p *keptPool[T]) get() *T {
	p.mu.Lock()
	if n := len(p.items); n > 0 {
		item := p.items[n-1]
		p.items[n-1] = nil
		p.items = p.items[:n-1]
		p.mu.Unlock()
		return item
	}
	p.mu.Unlock()
	return p.fresh()
}

func (p *keptPool[T]) put(item *T) {
	p.mu.Lock()
	if len(p.items) < p.limit {
		p.items = append(p.items, item)
	}
	p.mu.Unlock()
}
