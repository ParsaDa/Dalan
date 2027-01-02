package dalan

import "sync"

// failures keep why each way does not connect from this end, for the status file.
type failures struct {
	mu  sync.Mutex
	way map[string]string
}

// refuse notes why a way is closed; a nil error means that it opened.
func (t *tunnel) refuse(way string, err error) {
	f := &t.failures
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.way, way)
		return
	}
	if f.way == nil {
		f.way = map[string]string{}
	}
	f.way[way] = err.Error()
}

func (t *tunnel) failure(way string) string {
	t.failures.mu.Lock()
	defer t.failures.mu.Unlock()
	return t.failures.way[way]
}
