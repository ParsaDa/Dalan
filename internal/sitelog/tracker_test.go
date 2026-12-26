package sitelog

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 26, 15, 45, 0, 0, time.UTC)

// play feeds lines as Xray 26.12 prints them and returns the visits, also the ones settled by waiting.
func play(t *testing.T, tracked []string, wait time.Duration, lines string) []string {
	t.Helper()
	got := []string{}
	tr := NewTracker(func(v Visit) {
		got = append(got, strings.TrimSpace(fmt.Sprintf("%s %s %s %s %s", v.Email, v.Host, v.Path, v.Outcome, v.Reason)))
	})
	tr.Track(tracked)
	tr.Outbounds(map[string]string{"direct": "freedom", "blocked": "blackhole", "tunnel-de": "socks"})
	for line := range strings.Lines(lines) {
		if line = strings.TrimSpace(line); line != "" {
			tr.Line("2026/12/26 15:45:27.807033 "+line, start)
		}
	}
	tr.Tick(start.Add(wait))
	return got
}

func TestTrackerTellsHowEachConnectionEnded(t *testing.T) {
	for name, tc := range map[string]struct {
		wait  time.Duration
		lines string
		want  []string
	}{
		"opened, named by the site and not its address": {
			0, `
			[Info] [1] proxy/vless/inbound: received request for tcp:142.250.1.1:443
			[Info] [1] app/dispatcher: sniffed domain: www.youtube.com
			[Info] [1] app/dispatcher: default route for tcp:www.youtube.com:443
			from 5.5.5.5:47472 accepted tcp:142.250.1.1:443 [in-vless >> direct] email: ali
			[Info] [1] proxy/freedom: connection opened to tcp:www.youtube.com:443, local endpoint 1.1.1.1:3, remote endpoint 142.250.1.1:443`,
			[]string{"ali www.youtube.com direct opened"},
		},
		"route only keeps the address, the name is still used": {
			0, `
			[Info] [1] proxy/vless/inbound: received request for tcp:142.250.1.1:443
			[Info] [1] app/dispatcher: sniffed domain: www.youtube.com
			[Info] [1] app/dispatcher: default route for tcp:142.250.1.1:443
			from 5.5.5.5:47472 accepted tcp:142.250.1.1:443 [in-vless >> direct] email: ali
			[Info] [1] proxy/freedom: connection opened to tcp:142.250.1.1:443, local endpoint 1.1.1.1:3, remote endpoint 142.250.1.1:443`,
			[]string{"ali www.youtube.com direct opened"},
		},
		"no such name": {
			0, `
			[Info] [1395225132] proxy/vless/inbound: received request for tcp:127.0.0.1:19080
			[Info] [1395225132] app/dispatcher: sniffed domain: opened.test
			[Info] [1395225132] app/dispatcher: default route for tcp:opened.test:19080
			from 127.0.0.1:47472 accepted tcp:127.0.0.1:19080 [in-vless >> direct] email: ali
			[Info] [1395225132] app/proxyman/outbound: app/proxyman/outbound: failed to process outbound traffic > proxy/freedom: failed to open connection to tcp:opened.test:19080 > common/retry: [transport/internet/raw: failed to dial to dest > dial tcp: lookup opened.test on 203.0.113.53:53: no such host] > common/retry: all retry attempts failed`,
			[]string{"ali opened.test direct failed dns"},
		},
		"blocked by a rule, with the client named before the site": {
			0, `
			[Info] [3934846892] proxy/vless/inbound: received request for tcp:9.9.9.9:80
			from 127.0.0.1:52084 accepted tcp:9.9.9.9:80 [in-vless -> blocked] email: ali
			[Info] [3934846892] app/dispatcher: sniffed domain: blocked.test
			[Info] [3934846892] app/dispatcher: Hit route rule: [ads] so taking detour [blocked] for [tcp:blocked.test:80]`,
			[]string{"ali blocked.test blocked blocked"},
		},
		"blocked by the outbound's own firewall": {
			0, `
			[Info] [2] proxy/shadowsocks: tunnelling request to tcp:192.168.1.1:80
			from 127.0.0.1:58616 accepted tcp:192.168.1.1:80 [in-ss >> direct] email: ali
			[Info] [2] app/dispatcher: default route for tcp:192.168.1.1:80
			[Warning] [2] proxy/freedom: target blocked by a firewall rule: tcp:192.168.1.1:80, blackholing connection for 1m9s`,
			[]string{"ali 192.168.1.1 direct blocked"},
		},
		"the tunnel did not take it": {
			0, `
			[Info] [966971737] proxy/vless/inbound: received request for tcp:viatunnel.test:80
			[Info] [966971737] app/dispatcher: taking detour [tunnel-de] for [tcp:viatunnel.test:80]
			from 127.0.0.1:52090 accepted tcp:viatunnel.test:80 [in-vless -> tunnel-de] email: ali
			[Info] [966971737] app/proxyman/outbound: app/proxyman/outbound: failed to process outbound traffic > proxy/socks: failed to find an available destination > common/retry: [transport/internet/raw: failed to dial to dest > dial tcp 127.0.0.1:19099: connect: connection refused] > common/retry: all retry attempts failed`,
			[]string{"ali viatunnel.test tunnel-de failed connRefused"},
		},
		"a tunnel that says nothing carried it": {
			decideAfter, `
			[Info] [7] proxy/trojan: received request for tcp:a.test:443
			[Info] [7] app/dispatcher: taking detour [tunnel-de] for [tcp:a.test:443]
			from 127.0.0.1:52090 accepted tcp:a.test:443 [in -> tunnel-de] email: ali`,
			[]string{"ali a.test tunnel-de opened"},
		},
		"a direct dial that never answers": {
			decideAfter, `
			[Info] [7] proxy/trojan: received request for tcp:a.test:443
			[Info] [7] app/dispatcher: default route for tcp:a.test:443
			from 127.0.0.1:52090 accepted tcp:a.test:443 [in >> direct] email: ali`,
			[]string{"ali a.test direct failed timeout"},
		},
		"still undecided": {
			decideAfter - time.Second, `
			[Info] [7] proxy/trojan: received request for tcp:a.test:443
			from 127.0.0.1:52090 accepted tcp:a.test:443 [in >> direct] email: ali`,
			[]string{},
		},
		"a connection cut after it opened is not a failure": {
			decideAfter, `
			[Info] [7] proxy/trojan: received request for tcp:a.test:443
			from 127.0.0.1:52090 accepted tcp:a.test:443 [in >> direct] email: ali
			[Info] [7] proxy/freedom: connection opened to tcp:a.test:443, local endpoint 1.1.1.1:3, remote endpoint 1.2.3.4:443
			[Info] [7] app/proxyman/outbound: failed to process outbound traffic > proxy/freedom: connection ends > read tcp: connection reset by peer`,
			[]string{"ali a.test direct opened"},
		},
		"streams that share one number": {
			0, `
			[Info] [7] proxy/vless/inbound: received request for tcp:a.test:443
			[Info] [7] app/dispatcher: default route for tcp:a.test:443
			from 127.0.0.1:1 accepted tcp:a.test:443 [in >> direct] email: ali
			[Info] [7] proxy/vless/inbound: received request for tcp:b.test:443
			[Info] [7] app/dispatcher: default route for tcp:b.test:443
			from 127.0.0.1:1 accepted tcp:b.test:443 [in >> direct] email: ali
			[Info] [7] app/proxyman/outbound: failed to process outbound traffic > proxy/freedom: failed to open connection to tcp:a.test:443 > dial tcp 1.1.1.1:443: i/o timeout
			[Info] [7] proxy/freedom: connection opened to tcp:b.test:443, local endpoint 1.1.1.1:3, remote endpoint 1.2.3.4:443`,
			[]string{"ali a.test direct failed timeout", "ali b.test direct opened"},
		},
		"a client that is not recorded leaves nothing, and its line is not given to another": {
			decideAfter, `
			[Info] [7] proxy/vless/inbound: received request for tcp:a.test:443
			from 127.0.0.1:1 accepted tcp:a.test:443 [in -> blocked] email: sara
			[Info] [8] proxy/vless/inbound: received request for tcp:a.test:443
			from 127.0.0.1:1 accepted tcp:a.test:443 [in -> tunnel-de] email: ali`,
			[]string{"ali a.test tunnel-de opened"},
		},
		"name lookups are not visits": {
			decideAfter, `
			[Info] [7] proxy/vless/inbound: received request for udp:8.8.8.8:53
			from 127.0.0.1:1 accepted udp:8.8.8.8:53 [in >> direct] email: ali`,
			[]string{},
		},
		"a line without a number still counts": {
			pairWithin, `
			from 127.0.0.1:1 accepted tcp:a.test:443 [in -> tunnel-de] email: ali`,
			[]string{"ali a.test tunnel-de opened"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := play(t, []string{"ali"}, tc.wait, tc.lines); !slices.Equal(got, tc.want) {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestTrackerKeepsNothingAfterConnectionsAreSettled(t *testing.T) {
	tr := NewTracker(func(Visit) {})
	tr.Track([]string{"ali"})
	for i := range 1000 {
		tr.Line(fmt.Sprintf("2026/12/26 15:45:27.807033 [Info] [%d] proxy/trojan: received request for tcp:h%d.test:443", i+1, i%7), start)
		if i%2 == 0 {
			tr.Line(fmt.Sprintf("2026/12/26 15:45:27.807033 from 1.1.1.1:1 accepted tcp:h%d.test:443 [in >> direct] email: ali", i%5), start)
		}
	}
	tr.Tick(start.Add(decideAfter))
	if n := len(tr.byID) + len(tr.unpaired) + len(tr.accesses) + len(tr.requests) + len(tr.waiting); n != 0 {
		t.Fatalf("%d entries are still held: %d %d %d %d %d", n, len(tr.byID), len(tr.unpaired), len(tr.accesses), len(tr.requests), len(tr.waiting))
	}
}

func BenchmarkLine(b *testing.B) {
	tr := NewTracker(func(Visit) {})
	tr.Track([]string{"ali"})
	lines := []string{
		"2026/12/26 15:45:27.807033 [Info] [%d] proxy/vless/inbound: received request for tcp:a.test:443",
		"2026/12/26 15:45:27.807033 [Info] [%d] app/dispatcher: default route for tcp:a.test:443",
		"2026/12/26 15:45:27.807033 from 1.1.1.1:%d accepted tcp:a.test:443 [in >> direct] email: ali",
		"2026/12/26 15:45:27.807033 [Info] [%d] transport/internet/raw: dialing TCP to tcp:a.test:443",
		"2026/12/26 15:45:27.807033 [Info] [%d] proxy/freedom: connection opened to tcp:a.test:443, local endpoint 1.1.1.1:3, remote endpoint 1.2.3.4:443",
	}
	now, i := start, 0
	for b.Loop() {
		i++
		now = now.Add(time.Millisecond)
		for _, l := range lines {
			tr.Line(strings.Replace(l, "%d", fmt.Sprint(i), 1), now)
		}
	}
}
