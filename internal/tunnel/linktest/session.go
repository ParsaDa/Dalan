package linktest

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/portcheck"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
)

// DefaultPort is the control port of a test; the test tunnels use the two after it.
const DefaultPort = 7711

const (
	defaultTTL   = 30 * time.Minute
	defaultLimit = time.Hour
	maxPlan      = 100
	dialWait     = 10 * time.Second
	helloWait    = 10 * time.Second
	// answerWait outlasts the slowest silence of a healthy peer: stopping an engine that ignores its signal.
	answerWait = 45 * time.Second
	readyLimit = helperWait + answerWait
)

// Session holds the one invitation and the one test this server can have at a time.
type Session struct {
	engines []Engine
	ttl     time.Duration
	// relayPort offers the loopback port a method runs over.
	relayPort func() (int, error)

	mu        sync.Mutex
	resp      LinkTestResponder
	closeResp context.CancelFunc
	test      LinkTestRun
	stopTest  context.CancelFunc
	ended     sync.WaitGroup
}

// New is a session that can test the given engines.
func New(engines ...Engine) *Session {
	return &Session{engines: engines, ttl: defaultTTL, relayPort: func() (int, error) {
		return freeRelayPort(backpack.NewRelayPort)
	}}
}

func (s *Session) engine(id string) (Engine, error) {
	for _, e := range s.engines {
		if e.ID == id {
			if !e.installed() {
				return e, fmt.Errorf("%s is not installed on this server; install it first", e.Label)
			}
			return e, nil
		}
	}
	return Engine{}, fmt.Errorf("the connection test does not know the engine %q", id)
}

// State reads the session as the panel shows it.
func (s *Session) State() LinkTestState {
	st := LinkTestState{Engines: []LinkTestEngine{}}
	for _, e := range s.engines {
		st.Engines = append(st.Engines, LinkTestEngine{ID: e.ID, Label: e.Label, Installed: e.installed(), Methods: e.Methods})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st.Responder, st.Test = s.resp, s.test
	st.Responder.Rows = append([]LinkTestRow{}, s.resp.Rows...)
	st.Test.Rows = append([]LinkTestRow{}, s.test.Rows...)
	if st.Test.Status == "" {
		st.Test.Status = StatusIdle
	}
	return st
}

var errBothEnds = errors.New("this server is already one end of a connection test; the other end must be another server")

// StartResponder makes this server the entry end: it waits for the exit server on port and returns with a link
// for it. Port 0 is DefaultPort.
func (s *Session) StartResponder(engineID, host string, port int) error {
	if port == 0 {
		port = DefaultPort
	}
	if err := errors.Join(checkHost(host), checkPort(port)); err != nil {
		return err
	}
	e, err := s.engine(engineID)
	if err != nil {
		return err
	}
	i := invite{Version: wireVersion, Engine: engineID, Host: host, Port: port, Token: uuid.NewString()}
	link, err := i.link()
	if err != nil {
		return err
	}
	server, _, err := certificates(i.Token)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.resp.Active:
		return errors.New("a connection test link is already waiting for the exit server")
	case s.test.Status == StatusRunning:
		return errBothEnds
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", ":"+strconv.Itoa(port))
	if err != nil {
		return fmt.Errorf("port %d cannot be used for the test; pick another one: %w", port, portcheck.Explain(err, portcheck.NetworkTCP, port))
	}
	ctx, cancel := context.WithCancel(context.Background())
	expires := time.Now().Add(s.ttl)
	s.resp = LinkTestResponder{Active: true, Engine: engineID, Host: host, Port: port, Link: link, ExpiresAt: expires.UnixMilli()}
	s.closeResp = cancel
	s.ended.Go(func() {
		s.invite(ctx, tls.NewListener(ln, server), e, i, expires)
		cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.resp.Active, s.resp.Link, s.resp.Peer = false, "", ""
	})
	return nil
}

// StopResponder takes the link back and ends a test that runs against it.
func (s *Session) StopResponder() {
	s.mu.Lock()
	stop := s.closeResp
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// invite serves exit servers until the link expires; a test that has started may run past that.
func (s *Session) invite(ctx context.Context, ln net.Listener, e Engine, i invite, expires time.Time) {
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	timer := time.AfterFunc(time.Until(expires), func() { _ = ln.Close() })
	defer timer.Stop()
	busy := make(chan struct{}, 1)
	var running sync.WaitGroup
	defer running.Wait()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		running.Go(func() {
			// The limit also ends a stranger's connection that never says anything.
			limited, cancel := context.WithTimeout(ctx, defaultLimit)
			defer cancel()
			peer := newSession(limited, conn)
			defer conn.Close()
			hello, err := peer.receive(helloWait)
			if err != nil || hello.Op != opHello || !sameToken(hello.Token, i.Token) {
				return
			}
			refuse := func(code, why string) { _ = peer.send(message{Op: opRefuse, Code: code, Error: why}) }
			if hello.Version != wireVersion {
				refuse(CodeVersion, "the two servers run different Dalan versions")
				return
			}
			if len(hello.Plan) == 0 || len(hello.Plan) > maxPlan || slices.ContainsFunc(hello.Plan, func(m LinkTestMethod) bool { return !slices.Contains(e.Methods, m) }) {
				refuse(CodeVersion, "the exit server asks for a method this server does not know")
				return
			}
			if !e.installed() {
				refuse(CodeNotThere, e.Label+" is not installed on the entry server")
				return
			}
			select {
			case busy <- struct{}{}:
				defer func() { <-busy }()
			default:
				refuse(CodeBusy, "another test runs against this link")
				return
			}
			s.serve(peer, e, i, hello)
		})
	}
}

// serve is the entry's part of one test: for each method asked, make the tunnel, run its entry end and measure.
func (s *Session) serve(peer *session, e Engine, i invite, hello message) {
	exitIP, _, _ := net.SplitHostPort(peer.conn.RemoteAddr().String())
	s.mu.Lock()
	s.resp.Peer, s.resp.Rows = exitIP, waitingRows(hello.Plan)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.resp.Peer = ""
		stopRows(s.resp.Rows)
	}()
	if peer.send(message{Op: opWelcome}) != nil {
		return
	}
	for {
		ask, err := peer.receive(0)
		if err != nil || ask.Op != opMethod || ask.Index < 0 || ask.Index >= len(hello.Plan) {
			return
		}
		row := newRow(hello.Plan[ask.Index], StatusRunning)
		report := func(r LinkTestRow) {
			s.mu.Lock()
			s.resp.Rows[ask.Index] = r
			s.mu.Unlock()
			_ = peer.send(message{Op: opRow, Index: ask.Index, Row: &r})
		}
		row, err = s.entryEnd(peer, e, i, exitIP, hello.Speed, row, report)
		if peer.ctx.Err() != nil {
			return
		}
		report(finished(row, err))
	}
}

// errGivenUp is the exit's own failure, which it shows itself.
var errGivenUp = errors.New("the exit server could not start its end")

func (s *Session) entryEnd(peer *session, e Engine, i invite, exitIP string, speed bool, row LinkTestRow, report func(LinkTestRow)) (LinkTestRow, error) {
	row.Step = StepPrepare
	report(row)
	var run *end
	var t model.ServerTunnel
	var err error
	// A tunnel of the user's can hold the port at the exit, which only the exit can see.
	for range relayTries {
		if t, run, err = s.openEnds(peer, e, i, exitIP, LinkTestMethod{row.Mode, row.Method}, func() { report(row) }); codeOf(err) != codePortTaken {
			break
		}
	}
	if err != nil {
		if codeOf(err) == codePortTaken {
			err = failure{CodeStart, err}
		}
		return row, err
	}
	defer run.close()
	row.Step = StepConnect
	report(row)
	row, err = measure(peer.ctx, t, speed, row, report)
	if err != nil {
		row.Detail = run.log.String()
	}
	return row, err
}

// openEnds makes the tunnel of one method and starts it here and at the exit.
func (s *Session) openEnds(peer *session, e Engine, i invite, exitIP string, m LinkTestMethod, waiting func()) (model.ServerTunnel, *end, error) {
	relay, err := s.relayPort()
	if err != nil {
		return model.ServerTunnel{}, nil, asStart(err)
	}
	t, err := newTunnel(e.ID, m, i.Host, exitIP, tunnelPort(m, i.Port), relay)
	if err != nil {
		return t, nil, asStart(err)
	}
	link, err := tunnel.SetupLink(t)
	if err != nil {
		return t, nil, asStart(err)
	}
	run, err := startEnd(peer.ctx, e, t, waiting)
	if err != nil {
		return t, nil, err
	}
	if err := askExit(peer, link); err != nil {
		run.close()
		return t, nil, err
	}
	return t, run, nil
}

// askExit has the exit start its end of the tunnel in link.
func askExit(peer *session, link string) error {
	if err := peer.send(message{Op: opTunnel, Index: 0, Tunnel: link}); err != nil {
		return err
	}
	answer, err := peer.receive(readyLimit)
	if err != nil {
		return err
	}
	if answer.Op != opReady {
		return failure{answer.Code, fmt.Errorf("%w: %s", errGivenUp, answer.Error)}
	}
	return nil
}

// asStart marks an error without a code of its own as one from before the engine ran.
func asStart(err error) error {
	var f failure
	if errors.As(err, &f) {
		return err
	}
	return failure{CodeStart, err}
}

func newRow(m LinkTestMethod, status string) LinkTestRow {
	return LinkTestRow{Mode: m.Mode, Method: m.Method, Status: status, LossPct: -1}
}

func waitingRows(plan []LinkTestMethod) []LinkTestRow {
	rows := make([]LinkTestRow, len(plan))
	for i, m := range plan {
		rows[i] = newRow(m, RowWaiting)
	}
	return rows
}

// stopRows marks what a test left undone when it ended.
func stopRows(rows []LinkTestRow) {
	for i := range rows {
		if rows[i].Status == RowWaiting || rows[i].Status == StatusRunning {
			rows[i].Status, rows[i].Step, rows[i].Mbps = StatusStopped, "", 0
		}
	}
}

func finished(row LinkTestRow, err error) LinkTestRow {
	row.Step, row.Mbps, row.Status = "", 0, RowOK
	if err == nil {
		return row
	}
	row.Status, row.Code = StatusFailed, codeOf(err)
	if row.Code == CodeNeedsIPv6 {
		row.Status = RowSkipped
	}
	if row.Detail == "" && row.Code != CodeNoAnswer {
		row.Detail = err.Error()
	}
	return row
}

// StartTest makes this server the exit end and measures the methods against the entry server of link; none
// listed means every method of the link's engine. Without speed only the connection, ping and loss are measured.
func (s *Session) StartTest(link string, methods []LinkTestMethod, speed bool) error {
	i, err := parseLink(link)
	if err != nil {
		return err
	}
	e, err := s.engine(i.Engine)
	if err != nil {
		return err
	}
	plan := slices.Clone(e.Methods)
	if len(methods) > 0 {
		for _, m := range methods {
			if !slices.Contains(e.Methods, m) {
				return fmt.Errorf("%s has no method %q in a %s tunnel", e.Label, m.Method, m.Mode)
			}
		}
		plan = slices.DeleteFunc(plan, func(m LinkTestMethod) bool { return !slices.Contains(methods, m) })
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.test.Status == StatusRunning:
		return errors.New("a connection test is already running on this server")
	case s.resp.Active:
		return errBothEnds
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultLimit)
	s.stopTest = cancel
	s.test = LinkTestRun{
		Status: StatusRunning, Engine: e.ID, Host: i.Host, Speed: speed, Rows: waitingRows(plan), StartedAt: time.Now().UnixMilli(),
	}
	s.ended.Go(func() {
		defer cancel()
		err := s.runTest(ctx, e, i, plan, speed)
		s.finish(ctx, err)
	})
	return nil
}

// StopTest ends a running test; what it has measured so far stays.
func (s *Session) StopTest() {
	s.mu.Lock()
	stop := s.stopTest
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// Close ends both parts and waits until no engine of theirs runs.
func (s *Session) Close() {
	s.StopTest()
	s.StopResponder()
	s.ended.Wait()
}

func (s *Session) finish(ctx context.Context, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.test.FinishedAt = time.Now().UnixMilli()
	stopRows(s.test.Rows)
	switch {
	case err == nil:
		s.test.Status = StatusDone
	case errors.Is(ctx.Err(), context.Canceled):
		s.test.Status = StatusStopped
	default:
		s.test.Status, s.test.Code, s.test.Error = StatusFailed, codeOf(err), err.Error()
	}
}

func (s *Session) runTest(ctx context.Context, e Engine, i invite, plan []LinkTestMethod, speed bool) error {
	_, client, err := certificates(i.Token)
	if err != nil {
		return err
	}
	dialCtx, cancel := context.WithTimeout(ctx, dialWait)
	conn, err := (&tls.Dialer{Config: client}).DialContext(dialCtx, "tcp", i.addr())
	cancel()
	if err != nil {
		code := CodeUnreachable
		if errors.Is(err, errWrongPeer) {
			code = CodeRefused
		}
		return failure{code, err}
	}
	entry := newSession(ctx, conn)
	defer conn.Close()
	if err := entry.send(message{Op: opHello, Version: wireVersion, Token: i.Token, Speed: speed, Plan: plan}); err != nil {
		return failure{CodeLost, err}
	}
	answer, err := entry.receive(answerWait)
	switch {
	case err != nil:
		return failure{CodeLost, err}
	case answer.Op != opWelcome:
		return failure{answer.Code, errors.New(answer.Error)}
	}
	for index, m := range plan {
		if err := s.exitEnd(ctx, entry, e, index, m); err != nil {
			return failure{CodeLost, err}
		}
	}
	return nil
}

func (s *Session) setRow(index int, row LinkTestRow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.test.Rows[index] = row
}

// exitEnd is the exit's part of one method. It fails only when the entry server is gone; a method that does not
// work ends in its row.
func (s *Session) exitEnd(ctx context.Context, entry *session, e Engine, index int, m LinkTestMethod) error {
	row := newRow(m, StatusRunning)
	row.Step = StepPrepare
	s.setRow(index, row)
	if err := entry.send(message{Op: opMethod, Index: index}); err != nil {
		return err
	}
	var run *end
	defer func() {
		if run != nil {
			run.close()
		}
	}()
	var mine error
	for {
		answer, err := entry.receive(answerWait)
		if err != nil {
			return err
		}
		switch answer.Op {
		case opTunnel:
			if run, mine = s.joinTunnel(ctx, answer.Tunnel, e, m); mine != nil {
				if err := entry.send(message{Op: opGiveUp, Code: codeOf(mine), Error: mine.Error()}); err != nil {
					return err
				}
				continue
			}
			if err := entry.send(message{Op: opReady}); err != nil {
				return err
			}
		case opRow:
			if answer.Row == nil {
				continue
			}
			got := *answer.Row
			got.Mode, got.Method = m.Mode, m.Method
			if got.Code == CodeNoAnswer && run != nil {
				got.Detail = joinDetails(got.Detail, run.log.String())
			}
			s.setRow(index, got)
			if got.Status != StatusRunning {
				return nil
			}
		}
	}
}

func (s *Session) joinTunnel(ctx context.Context, link string, e Engine, m LinkTestMethod) (*end, error) {
	t, err := exitTunnel(link, e.ID, m)
	if err != nil {
		return nil, asStart(err)
	}
	run, err := startEnd(ctx, e, t, func() {})
	if err != nil {
		return nil, err
	}
	if err := run.answer(ctx, t); err != nil {
		run.close()
		if errors.Is(err, syscall.EADDRINUSE) {
			return nil, failure{codePortTaken, err}
		}
		return nil, asStart(err)
	}
	return run, nil
}

func joinDetails(entry, exit string) string {
	switch {
	case entry == "":
		return exit
	case exit == "" || exit == entry:
		return entry
	}
	return entry + "\n" + exit
}
