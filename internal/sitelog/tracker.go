// Package sitelog records which sites chosen clients opened, by reading the lines Xray writes for each connection.
package sitelog

import (
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	OutcomeOpened  = "opened"
	OutcomeBlocked = "blocked"
	OutcomeFailed  = "failed"

	ReasonDNS         = "dns"
	ReasonTimeout     = "timeout"
	ReasonRefused     = "connRefused"
	ReasonUnreachable = "unreachable"
	ReasonOther       = "other"

	// decideAfter is longer than the retries of a dial, so a slow failure is not taken for an open connection.
	decideAfter = 60 * time.Second
	// pairWithin is how far apart the two lines of one connection may arrive.
	pairWithin = 5 * time.Second
	maxPending = 50_000

	protocolFreedom   = "freedom"
	protocolBlackhole = "blackhole"
)

// Visit is one connection of a client and how it ended.
type Visit struct {
	Email   string
	Host    string
	Path    string
	Outcome string
	Reason  string
	At      time.Time
}

// request is a connection as the numbered lines of the core describe it.
type request struct {
	asked   string // destination the client named
	dest    string // destination after the core read the site's name
	sniffed string
	outcome string
	reason  string
	access  *access
	at      time.Time
	routed  bool
	done    bool
}

// access is the line that names the client; it carries no number, so it is paired by its destination.
type access struct {
	email, asked, tag string
	at                time.Time
	request           *request
}

// Tracker pairs the lines and reports finished visits of tracked clients.
type Tracker struct {
	mu        sync.Mutex
	report    func(Visit)
	tracked   map[string]bool
	protocols map[string]string

	byID     map[uint64][]*request
	unpaired map[string][]*request
	accesses map[string][]*access
	requests []numbered
	waiting  []*access
	swept    time.Time
}

type numbered struct {
	id uint64
	*request
}

func NewTracker(report func(Visit)) *Tracker {
	return &Tracker{
		report: report, tracked: map[string]bool{}, protocols: map[string]string{},
		byID: map[uint64][]*request{}, unpaired: map[string][]*request{}, accesses: map[string][]*access{},
	}
}

// Track replaces the clients whose visits are reported; the connections of anyone else are forgotten unread.
func (t *Tracker) Track(emails []string) {
	tracked := make(map[string]bool, len(emails))
	for _, e := range emails {
		tracked[e] = true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.tracked = tracked
}

// Outbounds tells the tracker the protocol behind each outbound tag, so a blocking one is known as such.
func (t *Tracker) Outbounds(protocols map[string]string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.protocols = protocols
}

// Line reads one line of the core's log.
func (t *Tracker) Line(line string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if now.Sub(t.swept) >= time.Second {
		t.sweep(now)
	}
	if len(t.tracked) == 0 {
		return
	}
	_, body, ok := splitTime(line)
	if !ok {
		return
	}
	if strings.HasPrefix(body, "from ") {
		t.accessLine(body, now)
		return
	}
	id, text, ok := splitID(body)
	if ok {
		t.numberedLine(id, text, now)
	}
}

// Tick settles what has waited long enough when the core is silent.
func (t *Tracker) Tick(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sweep(now)
}

// splitTime cuts "2026/12/26 15:45:23.795064 " off the front.
func splitTime(line string) (string, string, bool) {
	const stamp = len("2026/12/26 15:45:23.795064")
	if len(line) <= stamp+1 || line[4] != '/' || line[stamp] != ' ' {
		return "", "", false
	}
	return line[:stamp], line[stamp+1:], true
}

// splitID cuts "[Info] [123] " off the front; a line without a number belongs to no connection.
func splitID(body string) (uint64, string, bool) {
	_, rest, ok := strings.Cut(body, "] [")
	if !ok || !strings.HasPrefix(body, "[") {
		return 0, "", false
	}
	number, text, ok := strings.Cut(rest, "] ")
	if !ok {
		return 0, "", false
	}
	id, err := strconv.ParseUint(number, 10, 64)
	return id, text, err == nil
}

// accessLine reads "from SRC accepted DEST [in -> out] email: NAME".
func (t *Tracker) accessLine(body string, now time.Time) {
	head, email, ok := strings.Cut(body, " email: ")
	if !ok {
		return
	}
	_, rest, ok := strings.Cut(head, " accepted ")
	if !ok {
		return
	}
	dest, detour, _ := strings.Cut(rest, " [")
	tag := detour
	if end := strings.IndexByte(tag, ']'); end >= 0 {
		tag = tag[:end]
	}
	for _, arrow := range []string{" ==> ", " -> ", " >> "} {
		if _, out, found := strings.Cut(tag, arrow); found {
			tag = out
			break
		}
	}
	a := &access{email: strings.TrimSpace(email), asked: destination(dest), tag: tag, at: now}
	if a.asked == "" {
		return
	}
	if r := t.takeRequest(a.asked); r != nil {
		t.pair(r, a)
		return
	}
	t.accesses[a.asked] = append(t.accesses[a.asked], a)
	t.waiting = append(t.waiting, a)
}

func (t *Tracker) numberedLine(id uint64, text string, now time.Time) {
	if asked := requested(text); asked != "" {
		r := &request{asked: asked, dest: asked, at: now}
		if len(t.requests) >= maxPending {
			// Too much at once: the oldest is dropped untold, since how it ended is not known yet.
			t.requests[0].done = true
			t.settle(t.requests[0])
			t.requests = t.requests[1:]
		}
		t.byID[id] = append(t.byID[id], r)
		t.requests = append(t.requests, numbered{id, r})
		if a := t.takeAccess(asked); a != nil {
			t.pair(r, a)
		} else {
			t.unpaired[asked] = append(t.unpaired[asked], r)
		}
		return
	}
	open := t.byID[id]
	if len(open) == 0 {
		return
	}
	// Several streams can share one number; the destination tells them apart where a line has it.
	last := open[len(open)-1]
	about := func(dest string) *request {
		for _, r := range open {
			if !r.done && r.dest == dest {
				return r
			}
		}
		return last
	}
	switch {
	case strings.HasPrefix(text, "app/dispatcher: sniffed domain: "):
		last.sniffed = strings.TrimPrefix(text, "app/dispatcher: sniffed domain: ")
	case strings.HasPrefix(text, "app/dispatcher: default route for "):
		t.route(last, strings.TrimPrefix(text, "app/dispatcher: default route for "))
	case strings.HasPrefix(text, "app/dispatcher: ") && strings.Contains(text, "detour ["):
		if _, dest, ok := strings.Cut(text, " for ["); ok {
			t.route(last, strings.TrimSuffix(dest, "]"))
		}
	case strings.HasPrefix(text, "proxy/freedom: connection opened to "):
		dest, _, _ := strings.Cut(strings.TrimPrefix(text, "proxy/freedom: connection opened to "), ",")
		t.end(about(destination(dest)), OutcomeOpened, "")
	case strings.HasPrefix(text, "proxy/freedom: target blocked by a firewall rule: "):
		dest, _, _ := strings.Cut(strings.TrimPrefix(text, "proxy/freedom: target blocked by a firewall rule: "), ",")
		t.end(about(destination(dest)), OutcomeBlocked, "")
	case strings.Contains(text, "failed to process outbound traffic"):
		if !neverConnected(text) {
			return
		}
		r := last
		if _, dest, ok := strings.Cut(text, "failed to open connection to "); ok {
			dest, _, _ = strings.Cut(dest, " > ")
			r = about(destination(dest))
		}
		t.end(r, OutcomeFailed, failureReason(text))
	}
}

// requested returns the destination of an inbound's "received request for X" line and its variants.
func requested(text string) string {
	if !strings.HasPrefix(text, "proxy/") || strings.Contains(text, " via ") {
		return ""
	}
	_, rest, _ := strings.Cut(text, ": ")
	if strings.HasPrefix(rest, "processing from ") {
		if i := strings.LastIndex(rest, " to "); i >= 0 {
			return destination(rest[i+len(" to "):])
		}
		return ""
	}
	for _, lead := range []string{"received request for ", "tunnelling request to ", "tunneling request to ", "TCP Connect request to "} {
		if dest, ok := strings.CutPrefix(rest, lead); ok {
			dest, _, _ = strings.Cut(dest, " for user ")
			return destination(dest)
		}
	}
	return ""
}

// destination keeps only "tcp:host:port" and "udp:host:port"; name lookups on port 53 are not visits.
func destination(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "tcp:") && !strings.HasPrefix(s, "udp:") {
		return ""
	}
	if strings.HasSuffix(s, ":53") {
		return ""
	}
	return s
}

func neverConnected(text string) bool {
	for _, sign := range []string{"failed to open connection", "failed to find an available destination", "failed to dial", "failed to establish connection"} {
		if strings.Contains(text, sign) {
			return true
		}
	}
	return false
}

func failureReason(text string) string {
	switch {
	case strings.Contains(text, "no such host"), strings.Contains(text, "server misbehaving"), strings.Contains(text, "empty response"):
		return ReasonDNS
	case strings.Contains(text, "timeout"), strings.Contains(text, "deadline exceeded"), strings.Contains(text, "timed out"):
		return ReasonTimeout
	case strings.Contains(text, "connection refused"):
		return ReasonRefused
	case strings.Contains(text, "unreachable"), strings.Contains(text, "no route to host"):
		return ReasonUnreachable
	}
	return ReasonOther
}

func (t *Tracker) takeRequest(asked string) *request {
	list := t.unpaired[asked]
	if len(list) == 0 {
		return nil
	}
	t.shiftRequest(asked)
	return list[0]
}

func (t *Tracker) shiftRequest(asked string) {
	if rest := t.unpaired[asked][1:]; len(rest) > 0 {
		t.unpaired[asked] = rest
	} else {
		delete(t.unpaired, asked)
	}
}

func (t *Tracker) takeAccess(asked string) *access {
	list := t.accesses[asked]
	if len(list) == 0 {
		return nil
	}
	if rest := list[1:]; len(rest) > 0 {
		t.accesses[asked] = rest
	} else {
		delete(t.accesses, asked)
	}
	return list[0]
}

func (t *Tracker) pair(r *request, a *access) {
	r.access, a.request = a, r
	switch {
	case !t.tracked[a.email]:
		r.done = true
	case r.routed && t.protocols[a.tag] == protocolBlackhole:
		t.end(r, OutcomeBlocked, "")
	case r.outcome != "":
		t.end(r, r.outcome, r.reason)
	}
}

// route notes where the core sends a request, by which time it has read the site's name.
func (t *Tracker) route(r *request, dest string) {
	r.dest, r.routed = destination(dest), true
	if r.access != nil && t.protocols[r.access.tag] == protocolBlackhole {
		t.end(r, OutcomeBlocked, "")
	}
}

// end settles a request once its client is known; until then the outcome waits on it.
func (t *Tracker) end(r *request, outcome, reason string) {
	if r.done {
		return
	}
	r.outcome, r.reason = outcome, reason
	if r.access == nil {
		return
	}
	r.done = true
	t.emit(r.access, r, outcome, reason)
}

func (t *Tracker) emit(a *access, r *request, outcome, reason string) {
	if !t.tracked[a.email] {
		return
	}
	host := hostOf(a.asked)
	if r != nil {
		if h := hostOf(r.dest); h != "" {
			host = h
		}
		if r.sniffed != "" {
			host = r.sniffed
		}
	}
	if host == "" {
		return
	}
	t.report(Visit{Email: a.email, Host: strings.ToLower(host), Path: a.tag, Outcome: outcome, Reason: reason, At: a.at})
}

func hostOf(dest string) string {
	_, address, _ := strings.Cut(dest, ":")
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ""
	}
	return host
}

func (t *Tracker) sweep(now time.Time) {
	t.swept = now
	for len(t.requests) > 0 && now.Sub(t.requests[0].at) >= decideAfter {
		t.settle(t.requests[0])
		t.requests = t.requests[1:]
	}
	for len(t.waiting) > 0 && now.Sub(t.waiting[0].at) >= pairWithin {
		a := t.waiting[0]
		t.waiting = t.waiting[1:]
		if a.request != nil {
			continue
		}
		t.takeAccess(a.asked)
		outcome := OutcomeOpened
		if t.protocols[a.tag] == protocolBlackhole {
			outcome = OutcomeBlocked
		}
		t.emit(a, nil, outcome, "")
	}
}

// settle decides a connection nothing more was heard of: a direct one that opened would have said so, while
// other outbounds only speak up when they fail.
func (t *Tracker) settle(n numbered) {
	r := n.request
	if !r.done && r.access != nil {
		switch t.protocols[r.access.tag] {
		case protocolFreedom:
			t.end(r, OutcomeFailed, ReasonTimeout)
		case protocolBlackhole:
			t.end(r, OutcomeBlocked, "")
		default:
			t.end(r, OutcomeOpened, "")
		}
	}
	if r.access == nil && len(t.unpaired[r.asked]) > 0 && t.unpaired[r.asked][0] == r {
		t.shiftRequest(r.asked)
	}
	r.done = true
	if open := t.byID[n.id]; len(open) > 1 {
		t.byID[n.id] = open[1:]
	} else {
		delete(t.byID, n.id)
	}
}
