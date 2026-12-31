package dnstunnel

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"time"
)

// staleAfter is the age at which a status says nothing any more: its process is gone or hangs.
const staleAfter = 20 * time.Second

// DNSStatus is what the process of a DNS tunnel reports about one end.
type DNSStatus struct {
	At    int64 `json:"at" example:"1766966400"`
	Entry bool  `json:"entry" example:"true"`
	// Problem is why this end cannot work, such as a port 53 that another program holds.
	Problem string      `json:"problem" example:""`
	Engines []DNSEngine `json:"engines"`
	// Resolvers are the ones that have answered since the start, best first.
	Resolvers []DNSResolver `json:"resolvers"`
	// Record is the kind of DNS record that carries the data now.
	Record string `json:"record" example:"txt"`
	// Searched and SearchTotal show how far the search for resolvers is.
	Searched    int `json:"searched" example:"412"`
	SearchTotal int `json:"searchTotal" example:"1262"`
	// Queries and LastQuery tell at the exit whether the domains lead here.
	Queries   int64 `json:"queries" example:"18234"`
	LastQuery int64 `json:"lastQuery" example:"1766966399"`
	// UpRate and DownRate are bytes a second now; Up and Down count since the process started.
	UpRate   int64 `json:"upRate" example:"20480"`
	DownRate int64 `json:"downRate" example:"307200"`
	Up       int64 `json:"up" example:"1048576"`
	Down     int64 `json:"down" example:"52428800"`
	Streams  int64 `json:"streams" example:"14"`
}

// DNSEngine is one of the two ways side by side.
type DNSEngine struct {
	ID      string `json:"id" example:"vay"`
	Up      bool   `json:"up" example:"true"`
	DelayMs int64  `json:"delayMs" example:"180"`
	// Rate is how many bytes a second its last larger downloads got.
	Rate    int64 `json:"rate" example:"262144"`
	Streams int64 `json:"streams" example:"9"`
	Down    int64 `json:"down" example:"41943040"`
}

// DNSResolver is one resolver as measured from the entry server.
type DNSResolver struct {
	Addr    string `json:"addr" example:"178.22.122.100:53"`
	State   string `json:"state" example:"main"`
	Own     bool   `json:"own" example:"false"`
	DelayMs int64  `json:"delayMs" example:"42"`
	LossPct int    `json:"lossPct" example:"0"`
	Record  string `json:"record" example:"txt"`
	Answer  int    `json:"answer" example:"1000"`
}

// Works reports whether users can go through the tunnel now, as the entry sees it.
func (s DNSStatus) Works() bool {
	return s.Problem == "" && slices.ContainsFunc(s.Engines, func(e DNSEngine) bool { return e.Up })
}

func (e *entry) status() DNSStatus {
	s := DNSStatus{Entry: true}
	for _, c := range e.carriers {
		c.mu.Lock()
		s.Engines = append(s.Engines, DNSEngine{
			ID: c.id, Up: c.up, DelayMs: c.delay.Milliseconds(), Rate: int64(c.rate), Streams: c.streams.Load(), Down: c.down.Load(),
		})
		c.mu.Unlock()
		s.Up, s.Down, s.Streams = s.Up+c.upBytes.Load(), s.Down+c.down.Load(), s.Streams+c.streams.Load()
	}
	p := e.pool
	p.mu.Lock()
	defer p.mu.Unlock()
	s.Record, s.Searched, s.SearchTotal = p.set.Record, p.done, p.total
	for _, r := range p.byAddr {
		s.Resolvers = append(s.Resolvers, DNSResolver{
			Addr: r.addr, State: r.state(), Own: r.own, DelayMs: r.delay.Milliseconds(),
			LossPct: int(math.Round(r.loss * 100)), Record: r.record, Answer: r.size,
		})
	}
	order := []string{StateMain, StateWeak, StateResting}
	slices.SortFunc(s.Resolvers, func(a, b DNSResolver) int {
		return cmp.Or(cmp.Compare(slices.Index(order, a.State), slices.Index(order, b.State)),
			cmp.Compare(a.DelayMs, b.DelayMs), cmp.Compare(a.Addr, b.Addr))
	})
	return s
}

func (e *exit) status() DNSStatus {
	return DNSStatus{Queries: e.queries.Load(), LastQuery: e.lastQuery.Load()}
}

func (s DNSStatus) write(path string) error {
	if path == "" {
		return nil
	}
	s.At = time.Now().Unix()
	s.Engines = append([]DNSEngine{}, s.Engines...)
	s.Resolvers = append([]DNSResolver{}, s.Resolvers...)
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// ReadStatus reads what the process of a tunnel wrote last.
func ReadStatus(path string) (*DNSStatus, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("the DNS tunnel has just started")
	}
	if err != nil {
		return nil, err
	}
	var s DNSStatus
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("DNS tunnel status: %w", err)
	}
	if time.Since(time.Unix(s.At, 0)) > staleAfter {
		return nil, errors.New("the DNS tunnel has not reported for a while")
	}
	return &s, nil
}
