// Package linktest runs C-Tunnel's two-server connection test with the ctunnel tool of its release: the
// entry server answers probes, the exit server measures every method against it and prints the verdict.
package linktest

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// Status is where a test is: idle until the first run, then running and one of the three ends.
const (
	StatusIdle    = "idle"
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
	StatusStopped = "stopped"
)

const (
	maxOutput   = 64 << 10
	maxMethods  = 40
	maxLink     = 2048
	linkWait    = 10 * time.Second
	stopWait    = 3 * time.Second
	killWait    = 500 * time.Millisecond
	defaultTTL  = 30 * time.Minute
	defaultTest = 9 * time.Minute
)

var (
	linkRe   = regexp.MustCompile(`ctunnel-test://[A-Za-z0-9_-]+`)
	wholeRe  = regexp.MustCompile(`^ctunnel-test://[A-Za-z0-9_-]+$`)
	methodRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,19}$`)
)

// State is everything the panel shows of the test on this server.
type LinkTestState struct {
	Installed bool              `json:"installed" example:"true"`
	Responder LinkTestResponder `json:"responder"`
	Test      LinkTestRun       `json:"test"`
}

// LinkTestResponder is the entry end: the server that answers the probes and the link the exit server needs.
type LinkTestResponder struct {
	Active    bool   `json:"active" example:"true"`
	Host      string `json:"host" example:"203.0.113.10"`
	Link      string `json:"link" example:"ctunnel-test://eyJoIjoiMjAzLjAuMTEzLjEwIn0"`
	Output    string `json:"output" example:"responder ready: UDP 7712, TCP 7711"`
	ExpiresAt int64  `json:"expiresAt" example:"1795000000000"`
}

// LinkTestRun is the exit end: the run that measures every method against the entry server.
type LinkTestRun struct {
	Status     string   `json:"status" example:"done"`
	Methods    []string `json:"methods" example:"[\"tcp\",\"udp\"]"`
	Output     string   `json:"output" example:"CONNECTION TEST — 203.0.113.10"`
	Error      string   `json:"error" example:""`
	StartedAt  int64    `json:"startedAt" example:"1795000000000"`
	FinishedAt int64    `json:"finishedAt" example:"1795000060000"`
}

// Session holds the one responder and the one test this server can have at a time.
type Session struct {
	// ResponderTTL and TestTimeout bound how long each lives; New sets the defaults.
	ResponderTTL, TestTimeout time.Duration

	binary string
	mu     sync.Mutex
	resp   *job
	host   string
	link   string
	expiry time.Time
	run    *job
	test   LinkTestRun
}

// New is a session that runs the ctunnel tool at binary.
func New(binary string) *Session {
	return &Session{binary: binary, ResponderTTL: defaultTTL, TestTimeout: defaultTest}
}

// State reads the session as the panel shows it.
func (s *Session) State() LinkTestState {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := LinkTestState{Installed: s.installed(), Test: s.test}
	st.Test.Methods = append([]string{}, s.test.Methods...)
	if st.Test.Status == "" {
		st.Test.Status = StatusIdle
	}
	if s.resp != nil {
		st.Responder.Host, st.Responder.Output = s.host, s.resp.out.String()
		if s.resp.alive() {
			st.Responder.Active, st.Responder.Link = true, s.link
			st.Responder.ExpiresAt = s.expiry.UnixMilli()
		}
	}
	if s.run != nil && st.Test.Status == StatusRunning {
		st.Test.Output = s.run.out.String()
	}
	return st
}

func (s *Session) installed() bool {
	info, err := os.Stat(s.binary)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o100 != 0
}

var errNotInstalled = errors.New("the C-Tunnel tool is not installed on this server; install C-Tunnel first")

// StartResponder starts answering probes and returns once the link for the exit server is known. An empty
// host lets the tool pick this server's address.
func (s *Session) StartResponder(host string) error {
	if host != "" {
		if ip := net.ParseIP(host); ip == nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsMulticast() {
			return fmt.Errorf("the address of this server must be a public IPv4 address, not %q", host)
		}
	}
	if !s.installed() {
		return errNotInstalled
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resp != nil && s.resp.alive() {
		return errors.New("the responder is already running")
	}
	args := []string{"conntest-server"}
	if host != "" {
		args = append(args, host)
	}
	j, err := start(s.binary, args, s.ResponderTTL)
	if err != nil {
		return err
	}
	link, err := j.waitFor(linkRe, linkWait)
	if err != nil {
		j.stop(stopWait)
		return fmt.Errorf("the C-Tunnel responder did not start: %w", err)
	}
	s.resp, s.host, s.link, s.expiry = j, host, link, time.Now().Add(s.ResponderTTL)
	return nil
}

// StopResponder stops the responder; it does nothing when none runs.
func (s *Session) StopResponder() {
	s.mu.Lock()
	j := s.resp
	s.mu.Unlock()
	if j != nil {
		j.stop(stopWait)
	}
}

// StartTest runs the connection test against the link of an entry server, for the listed methods or, with
// none listed, for all of them.
func (s *Session) StartTest(link string, methods []string) error {
	if len(link) > maxLink || !wholeRe.MatchString(link) {
		return errors.New("the link must be the ctunnel-test:// link the entry server printed")
	}
	only, err := cleanMethods(methods)
	if err != nil {
		return err
	}
	if !s.installed() {
		return errNotInstalled
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.test.Status == StatusRunning {
		return errors.New("a test is already running")
	}
	args := []string{"conntest"}
	if len(only) > 0 {
		args = append(args, "-only", strings.Join(only, ","))
	}
	j, err := start(s.binary, append(args, link), s.TestTimeout)
	if err != nil {
		return err
	}
	s.run = j
	s.test = LinkTestRun{Status: StatusRunning, Methods: only, StartedAt: time.Now().UnixMilli()}
	go s.finish(j)
	return nil
}

func (s *Session) finish(j *job) {
	<-j.done
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run != j {
		return
	}
	s.test.Output, s.test.FinishedAt = j.out.String(), time.Now().UnixMilli()
	switch {
	case j.stopped.Load():
		s.test.Status = StatusStopped
	case errors.Is(j.ctx.Err(), context.DeadlineExceeded):
		s.test.Status, s.test.Error = StatusFailed, "the test took too long and was stopped"
	case j.err != nil:
		s.test.Status, s.test.Error = StatusFailed, lastLine(s.test.Output, j.err)
	default:
		s.test.Status = StatusDone
	}
}

// StopTest stops a running test; it does nothing when none runs.
func (s *Session) StopTest() {
	s.mu.Lock()
	j := s.run
	running := s.test.Status == StatusRunning
	s.mu.Unlock()
	if j != nil && running {
		j.stop(stopWait)
	}
}

func cleanMethods(methods []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, m := range methods {
		if !methodRe.MatchString(m) {
			return nil, fmt.Errorf("%q is not a method name", m)
		}
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	if len(out) > maxMethods {
		return nil, fmt.Errorf("at most %d methods can be tested at once", maxMethods)
	}
	return out, nil
}

func lastLine(output string, fallback error) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return last
	}
	return fallback.Error()
}

// job is one run of the tool: its output so far and whether it still runs.
type job struct {
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	out     *tail
	err     error
	stopped atomic.Bool
}

func start(binary string, args []string, limit time.Duration) (*job, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	out := &tail{}
	argv := underTerminal(binary, args)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = out, out, killWait
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	j := &job{ctx: ctx, cancel: cancel, done: make(chan struct{}), out: out}
	go func() {
		j.err = cmd.Wait()
		cancel()
		close(j.done)
	}()
	return j, nil
}

// underTerminal wraps the command in script(1) so it sees a terminal: ctunnel prints its rows only
// to one, and the panel then shows them as they arrive. Without script the command runs plain.
func underTerminal(binary string, args []string) []string {
	script, err := exec.LookPath("script")
	if err != nil {
		return append([]string{binary}, args...)
	}
	quoted := make([]string, 0, len(args)+1)
	for _, word := range append([]string{binary}, args...) {
		quoted = append(quoted, "'"+strings.ReplaceAll(word, "'", `'\''`)+"'")
	}
	return []string{script, "-qefc", strings.Join(quoted, " "), "/dev/null"}
}

func (j *job) alive() bool {
	select {
	case <-j.done:
		return false
	default:
		return true
	}
}

func (j *job) stop(wait time.Duration) {
	j.stopped.Store(true)
	j.cancel()
	select {
	case <-j.done:
	case <-time.After(wait):
	}
}

// waitFor returns the first match of re in the output, or why there is none: the run ended or took too long.
func (j *job) waitFor(re *regexp.Regexp, within time.Duration) (string, error) {
	deadline := time.After(within)
	for {
		if m := re.FindString(j.out.String()); m != "" {
			return m, nil
		}
		select {
		case <-j.done:
			if m := re.FindString(j.out.String()); m != "" {
				return m, nil
			}
			return "", errors.New(lastLine(j.out.String(), j.err))
		case <-deadline:
			return "", errors.New("it printed no link in time")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// tail keeps the end of what a run printed, which is where its verdict is. It plays the output like a
// terminal would, so a live table that redraws its rows in place reads as one table, not a log of redraws.
type tail struct {
	mu      sync.Mutex
	lines   [][]rune
	row     int
	col     int
	pending []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	data := append(t.pending, p...)
	t.pending = nil
	for len(data) > 0 {
		if data[0] == 0x1b {
			n, complete := t.escape(data)
			if !complete {
				t.pending = append([]byte(nil), data...)
				break
			}
			data = data[n:]
			continue
		}
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size == 1 && !utf8.FullRune(data) {
			t.pending = append([]byte(nil), data...)
			break
		}
		data = data[size:]
		t.put(r)
	}
	t.trim()
	return len(p), nil
}

// escape applies one escape sequence at the start of data and says how long it was; complete is false
// while the rest of it has not arrived yet.
func (t *tail) escape(data []byte) (n int, complete bool) {
	if len(data) < 2 {
		return 0, false
	}
	if data[1] != '[' {
		return 2, true
	}
	end := 2
	for end < len(data) && (data[end] < 0x40 || data[end] > 0x7e) {
		end++
	}
	if end == len(data) {
		return 0, false
	}
	count := 1
	if v, err := strconv.Atoi(strings.TrimLeft(string(data[2:end]), "?")); err == nil && v > 0 {
		count = v
	}
	arg := string(data[2:end])
	switch data[end] {
	case 'A':
		t.row = max(0, t.row-count)
	case 'B':
		t.moveDown(count)
	case 'F':
		t.row, t.col = max(0, t.row-count), 0
	case 'E':
		t.moveDown(count)
		t.col = 0
	case 'H':
		t.row, t.col = 0, 0
	case 'J':
		t.ensure()
		if arg == "2" || arg == "3" {
			t.lines, t.row, t.col = [][]rune{{}}, 0, 0
		} else {
			t.lines = append(t.lines[:t.row], clip(t.lines[t.row], t.col))
		}
	case 'K':
		t.ensure()
		if arg == "2" {
			t.lines[t.row] = []rune{}
		} else {
			t.lines[t.row] = clip(t.lines[t.row], t.col)
		}
	}
	return end + 1, true
}

func (t *tail) put(r rune) {
	switch r {
	case '\n':
		t.moveDown(1)
		t.col = 0
	case '\r':
		t.col = 0
	default:
		t.ensure()
		line := t.lines[t.row]
		for len(line) < t.col {
			line = append(line, ' ')
		}
		if t.col < len(line) {
			line[t.col] = r
		} else {
			line = append(line, r)
		}
		t.lines[t.row] = line
		t.col++
	}
}

func (t *tail) moveDown(n int) {
	t.row += n
	t.ensure()
}

func (t *tail) ensure() {
	for len(t.lines) <= t.row {
		t.lines = append(t.lines, []rune{})
	}
}

func clip(line []rune, col int) []rune {
	if col < len(line) {
		return line[:col]
	}
	return line
}

// trim drops the oldest lines once the screen outgrows maxOutput; the cursor moves up with them.
func (t *tail) trim() {
	size := 0
	for _, l := range t.lines {
		size += len(string(l)) + 1
	}
	for size > maxOutput && len(t.lines) > 1 && t.row > 0 {
		size -= len(string(t.lines[0])) + 1
		t.lines = t.lines[1:]
		t.row--
	}
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	parts := make([]string, len(t.lines))
	for i, l := range t.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}
