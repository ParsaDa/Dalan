package certstore

import (
	"crypto/tls"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Source names the two files of one pair.
type Source struct{ CertFile, KeyFile string }

// filePair serves a pair from disk and picks up a renewed one without a restart.
type filePair struct {
	src   Source
	mu    sync.Mutex
	stamp [2]time.Time
	cert  *tls.Certificate
}

func (p *filePair) load() (*tls.Certificate, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var stamp [2]time.Time
	for i, path := range []string{p.src.CertFile, p.src.KeyFile} {
		if info, err := os.Stat(path); err == nil {
			stamp[i] = info.ModTime()
		}
	}
	if p.cert != nil && stamp == p.stamp {
		return p.cert, nil
	}
	cert, err := tls.LoadX509KeyPair(p.src.CertFile, p.src.KeyFile)
	if err != nil {
		if p.cert != nil { // half-written renewal: keep serving the old pair until the new one loads
			return p.cert, nil
		}
		return nil, err
	}
	p.cert, p.stamp = &cert, stamp
	return p.cert, nil
}

func (p *filePair) covers(name string, now time.Time) (time.Time, bool) {
	cert, err := p.load()
	if err != nil || cert.Leaf == nil || now.After(cert.Leaf.NotAfter) || cert.Leaf.VerifyHostname(name) != nil {
		return time.Time{}, false
	}
	return cert.Leaf.NotAfter, true
}

var stored atomic.Pointer[[]*filePair]

// Publish replaces the pairs that every TLS listener of the panel may pick from.
func Publish(sources []Source) {
	pairs := make([]*filePair, 0, len(sources))
	for _, src := range sources {
		pairs = append(pairs, &filePair{src: src})
	}
	stored.Store(&pairs)
}

// ServerConfig serves the certificate at the given files, and for a name that it does not cover
// the stored one that does.
func ServerConfig(certFile, keyFile string) (*tls.Config, error) {
	fallback := &filePair{src: Source{certFile, keyFile}}
	if _, err := fallback.load(); err != nil {
		return nil, err
	}
	return &tls.Config{GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		return pick(fallback, hello.ServerName, time.Now())
	}}, nil
}

// Find gives the files of the pair, stored or in more, that covers a name for the longest time.
func Find(name string, more ...Source) (src Source, ok bool) {
	var pairs []*filePair
	if p := stored.Load(); p != nil {
		pairs = append(pairs, *p...)
	}
	for _, s := range more {
		pairs = append(pairs, &filePair{src: s})
	}
	p, _ := best(pairs, name, time.Now())
	if p == nil {
		return Source{}, false
	}
	return p.src, true
}

func best(pairs []*filePair, name string, now time.Time) (longest *filePair, until time.Time) {
	for _, p := range pairs {
		if end, ok := p.covers(name, now); ok && end.After(until) {
			longest, until = p, end
		}
	}
	return longest, until
}

func pick(fallback *filePair, name string, now time.Time) (*tls.Certificate, error) {
	if name == "" {
		return fallback.load()
	}
	if _, ok := fallback.covers(name, now); ok {
		return fallback.load()
	}
	if pairs := stored.Load(); pairs != nil {
		if p, _ := best(*pairs, name, now); p != nil {
			return p.load()
		}
	}
	return fallback.load()
}
