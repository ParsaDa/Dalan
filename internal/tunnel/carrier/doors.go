package carrier

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
)

// Doors keeps one relay listening per address, inside this process.
type Doors struct {
	mu   sync.Mutex
	open map[Relay]context.CancelFunc
}

// Sync opens the doors that are missing and closes those no longer listed. An address that cannot be taken is
// reported once all the others are in place.
func (d *Doors) Sync(want []Relay) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.open == nil {
		d.open = map[Relay]context.CancelFunc{}
	}
	wanted := make(map[Relay]bool, len(want))
	for _, r := range want {
		wanted[r] = true
	}
	for r, stop := range d.open {
		if !wanted[r] {
			stop()
			delete(d.open, r)
		}
	}
	var errs []error
	for _, r := range want {
		if _, ok := d.open[r]; ok {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		// The tunnel's interface comes and goes with its engine, so the address may not exist yet.
		l, err := (&net.ListenConfig{Control: freebind}).Listen(ctx, "tcp", r.Listen)
		if err != nil {
			cancel()
			errs = append(errs, fmt.Errorf("tunnel relay on %s: %w", r.Listen, err))
			continue
		}
		go accept(ctx, l, r.Dial)
		d.open[r] = func() {
			cancel()
			_ = l.Close()
		}
	}
	return errors.Join(errs...)
}
