package dnspick

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/miekg/dns"
)

const (
	// ReasonNoAnswer is a resolver that stays silent, ReasonClosed an HTTPS address that cannot be reached, and
	// ReasonChanged answers that somebody on the way replaced.
	ReasonNoAnswer = "noAnswer"
	ReasonClosed   = "closed"
	ReasonChanged  = "changed"

	plainTimeout = 2 * time.Second
	dohTimeout   = 6 * time.Second
	askedTimes   = 3
	dnsMessage   = "application/dns-message"
	// MaxOwn bounds the addresses of the admin's own that one test asks.
	MaxOwn = 10
)

// dohTLS is replaced by tests, whose resolver has a certificate of its own.
var dohTLS *tls.Config

// Asked names.
var (
	ordinaryName = "example.com."
	// filteredName is blocked in Iran, where the answer is replaced on the way whatever resolver is asked.
	filteredName = "www.facebook.com."
	censorNet    = netip.MustParsePrefix("10.10.34.0/24")
)

// Speed is how a resolver answers from this server: 0 ms with a reason when it does not.
type Speed struct {
	Id          string  `json:"id" example:"cloudflare"`
	PlainMs     float64 `json:"plainMs" example:"9.4"`
	PlainReason string  `json:"plainReason" example:""`
	DohMs       float64 `json:"dohMs" example:"12.1"`
	DohReason   string  `json:"dohReason" example:""`
}

// Measure asks every resolver both ways at once, from this server's own internet.
func Measure(ctx context.Context, providers []Provider) []Speed {
	out := make([]Speed, len(providers))
	var wg sync.WaitGroup
	for i, p := range providers {
		out[i].Id = p.Id
		if len(p.Plain) > 0 {
			wg.Go(func() { out[i].PlainMs, out[i].PlainReason = plainSpeed(ctx, hostPort(p.Plain[0])) })
		}
		if p.Doh != "" {
			wg.Go(func() { out[i].DohMs, out[i].DohReason = dohSpeed(ctx, p.Doh) })
		}
	}
	wg.Wait()
	return out
}

// Answers reports whether a resolver can be used the way the choice asks it.
func (s Speed) Answers(p Provider, doh bool) bool {
	if p.overHTTPS(doh) {
		return s.DohReason == ""
	}
	return s.PlainReason != ReasonNoAnswer
}

func plainSpeed(ctx context.Context, address string) (float64, string) {
	client := &dns.Client{Timeout: plainTimeout}
	ask := func(name string) (*dns.Msg, time.Duration, error) {
		return client.ExchangeContext(ctx, new(dns.Msg).SetQuestion(name, dns.TypeA), address)
	}
	changed := make(chan bool, 1)
	go func() {
		answer, _, err := ask(filteredName)
		changed <- err == nil && replaced(answer)
	}()
	ms, err := median(func() (time.Duration, error) {
		answer, took, err := ask(ordinaryName)
		if err == nil && replaced(answer) {
			err = errors.New("replaced")
		}
		return took, err
	})
	if <-changed {
		return ms, ReasonChanged
	}
	if err != nil {
		return 0, ReasonNoAnswer
	}
	return ms, ""
}

func replaced(answer *dns.Msg) bool {
	return slices.ContainsFunc(answer.Answer, func(rr dns.RR) bool {
		a, ok := rr.(*dns.A)
		if !ok {
			return false
		}
		ip, ok := netip.AddrFromSlice(a.A.To4())
		return ok && censorNet.Contains(ip)
	})
}

// median lets one of the questions get lost, which happens to a good resolver too.
func median(ask func() (time.Duration, error)) (float64, error) {
	var took []time.Duration
	var last error
	for i := 0; i < askedTimes && i-len(took) < 2; i++ {
		if d, err := ask(); err != nil {
			last = err
		} else {
			took = append(took, d)
		}
	}
	if len(took) < askedTimes-1 {
		return 0, last
	}
	slices.Sort(took)
	return float64(took[len(took)/2].Microseconds()) / 1000, nil
}

func dohSpeed(ctx context.Context, address string) (float64, string) {
	ctx, cancel := context.WithTimeout(ctx, dohTimeout)
	defer cancel()
	transport := &http.Transport{
		Proxy: nil, DialContext: (&net.Dialer{Timeout: dohTimeout}).DialContext,
		TLSClientConfig: dohTLS, ForceAttemptHTTP2: true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	ask := func() (time.Duration, error) {
		started := time.Now()
		err := askOverHTTPS(ctx, client, address)
		return time.Since(started), err
	}
	// The first question opens the connection, which Xray keeps open afterwards.
	if _, err := ask(); err != nil {
		return 0, ReasonClosed
	}
	ms, err := median(ask)
	if err != nil {
		return 0, ReasonClosed
	}
	return ms, ""
}

func askOverHTTPS(ctx context.Context, client *http.Client, address string) error {
	question := new(dns.Msg).SetQuestion(ordinaryName, dns.TypeA)
	question.Id = 0
	body, err := question.Pack()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", dnsMessage)
	req.Header.Set("Accept", dnsMessage)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, dns.MaxMsgSize))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	answer := new(dns.Msg)
	if err := answer.Unpack(raw); err != nil {
		return err
	}
	if !answer.Response {
		return errors.New("not a DNS answer")
	}
	return nil
}
