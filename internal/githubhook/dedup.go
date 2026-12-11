package githubhook

import "sync"

// maxDeliveries is how many X-GitHub-Delivery ids are remembered.
const maxDeliveries = 1024

// Dedup is an in-memory set of the last maxDeliveries delivery ids.
// GitHub retries a non-2xx with the same id; there is no Redis in this process.
type Dedup struct {
	mu    sync.Mutex
	ids   map[string]struct{}
	order []string
}

// Has reports whether id was stored. An empty id is never stored.
func (d *Dedup) Has(id string) bool {
	if id == "" {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	_, ok := d.ids[id]
	return ok
}

// Add stores id. An id that is already stored does not evict another.
// The oldest id is dropped when the set is full. An empty id is ignored.
func (d *Dedup) Add(id string) {
	if id == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ids == nil {
		d.ids = make(map[string]struct{})
	}
	if _, ok := d.ids[id]; ok {
		return
	}
	if len(d.order) == maxDeliveries {
		delete(d.ids, d.order[0])
		d.order = append([]string(nil), d.order[1:]...)
	}
	d.order = append(d.order, id)
	d.ids[id] = struct{}{}
}
