package linktest

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/portcheck"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/carrier"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/engine"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/rakhsh"
)

// Engine is one engine the test can run: where its binary is and how to supervise it with its files in dir.
type Engine struct {
	ID, Label, Binary string
	Supervisor        func(binary, dir string) *engine.Supervisor
	Methods           []LinkTestMethod
}

// BackPack, Rakhsh and CTunnel describe the three engines; binary is where this server keeps each.
func BackPack(binary string) Engine {
	methods := inMode(model.TunnelModeReverse, backpack.Transports)
	return Engine{
		ID: model.TunnelEngineBackpack, Label: "BackPack", Binary: binary, Supervisor: backpack.NewSupervisor,
		Methods: append(methods, inMode(model.TunnelModeDirect, backpack.DirectCarriers)...),
	}
}

func Rakhsh(binary string) Engine {
	methods := inMode(model.TunnelModeReverse, rakhsh.Carriers)
	return Engine{
		ID: model.TunnelEngineRakhsh, Label: "Rakhsh", Binary: binary, Supervisor: rakhsh.NewSupervisor,
		Methods: append(methods, inMode(model.TunnelModeDirect, rakhsh.Carriers)...),
	}
}

func CTunnel(binary string) Engine {
	e, _ := forwarder.ByID(model.TunnelEngineCTunnel)
	var names []string
	for _, t := range e.Transports {
		names = append(names, t.ID)
	}
	return Engine{
		ID: e.ID, Label: "C-Tunnel", Binary: binary, Supervisor: e.NewSupervisor,
		Methods: append(inMode(model.TunnelModeReverse, names), inMode(model.TunnelModeDirect, names)...),
	}
}

// Dalan is the panel's own engine, so binary is the panel itself.
func Dalan(binary string) Engine {
	e, _ := forwarder.ByID(model.TunnelEngineDalan)
	var names []string
	for _, t := range e.Transports {
		names = append(names, t.ID)
	}
	return Engine{
		ID: e.ID, Label: e.Label, Binary: binary, Supervisor: e.NewSupervisor,
		Methods: append(inMode(model.TunnelModeReverse, names), inMode(model.TunnelModeDirect, names)...),
	}
}

func inMode(mode string, names []string) []LinkTestMethod {
	out := make([]LinkTestMethod, len(names))
	for i, name := range names {
		out[i] = LinkTestMethod{Mode: mode, Method: name}
	}
	return out
}

func (e Engine) installed() bool {
	info, err := os.Stat(e.Binary)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o100 != 0
}

// The test tunnels stay clear of the user's: a name and an interface no form gives, and a pair of addresses
// outside the ones the panel hands out.
const (
	tunnelName    = "dltest"
	tunnelID      = 90001
	testLocalIP   = "10.10.253.1/30"
	testPeerIP    = "10.10.253.2"
	needsIPv6     = "shabdiz-gre6"
	carrierMasque = "masque"
	// testUDPPorts are below the ranges that the user's Dalan tunnels get.
	testUDPPorts = "19456-20479"
	testRawPorts = "19440-19455"
)

// failure is why a method could not be measured, with the word the panel translates.
type failure struct {
	code string
	err  error
}

func (f failure) Error() string { return f.err.Error() }
func (f failure) Unwrap() error { return f.err }

// tunnelPort is where a method's tunnel runs: beside the control port, and one further for the methods that forge
// TCP packets, because those cannot take a port on which a real TCP tunnel has just closed.
func tunnelPort(m LinkTestMethod, control int) int {
	if m.Method == "pck" || m.Method == "faketcp" {
		return control + 2
	}
	return control + 1
}

// newTunnel makes the entry end the way the panel's own form does, so the test runs what a real tunnel would.
func newTunnel(engineID string, m LinkTestMethod, entryIP, exitIP string, port, relay int) (model.ServerTunnel, error) {
	spec := tunnel.PortalSpec{
		Name: tunnelName, Engine: engineID, Mode: m.Mode, Transport: m.Method, Port: port,
		Address: entryIP, Options: map[string]any{},
	}
	dialer := exitIP
	if m.Mode == model.TunnelModeDirect {
		spec.Address, dialer = exitIP, entryIP
	}
	switch engineID {
	case model.TunnelEngineBackpack:
		if m.Mode == model.TunnelModeDirect {
			spec.Transport = ""
			spec.Options = map[string]any{"carrier": m.Method, "local_ip": testLocalIP, "peer_ip": testPeerIP}
			if m.Method == carrierMasque {
				spec.Address = entryIP
			}
		}
	case model.TunnelEngineRakhsh:
		if m.Method == needsIPv6 {
			return model.ServerTunnel{}, failure{CodeNeedsIPv6, errors.New("this carrier runs between IPv6 addresses only")}
		}
		if slices.Contains(rakhsh.RawCarriers, m.Method) {
			spec.Options["peer_ip"] = dialer
		}
		if rakhsh.IsDatagram(m.Method) {
			endpoint := "127.0.0.1:" + strconv.Itoa(relay)
			spec.ForwardPorts = []string{endpoint + "=" + endpoint + "/udp"}
		}
	case model.TunnelEngineCTunnel:
		spec.Options["dialerIp"] = dialer
	case model.TunnelEngineDalan:
		if m.Method == "auto" || m.Method == "udp" {
			spec.Options["udpPorts"] = testUDPPorts
		}
		if m.Method == "raw" {
			spec.Options["rawPorts"] = testRawPorts
		}
	}
	t, err := tunnel.NewPortal(spec)
	t.Id = tunnelID
	if t.RelayPort > 0 {
		t.RelayPort = relay
	}
	return t, err
}

const (
	relayTries = 5
	// codePortTaken stays between the two servers: it asks the entry for another relay port.
	codePortTaken = "portTaken"
)

// freeRelayPort draws until it has a loopback port that no program here holds.
func freeRelayPort(draw func() (int, error)) (int, error) {
	for range 100 {
		port, err := draw()
		if err != nil {
			return 0, err
		}
		if loopbackFree(port) {
			return port, nil
		}
	}
	return 0, errors.New("no loopback port is free for the test tunnel")
}

func loopbackFree(port int) bool {
	var listen net.ListenConfig
	ctx := context.Background()
	at := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	ln, err := listen.Listen(ctx, "tcp", at)
	if err != nil {
		return false
	}
	defer ln.Close()
	pc, err := listen.ListenPacket(ctx, "udp", at)
	if err != nil {
		return false
	}
	return pc.Close() == nil
}

// exitTunnel reads the other end of the test tunnel and refuses one that is not the method this server asked for.
func exitTunnel(link, engineID string, m LinkTestMethod) (model.ServerTunnel, error) {
	t, err := tunnel.ParseSetupLink(link)
	if err != nil {
		return t, err
	}
	if t.Mode == "" {
		t.Mode = model.TunnelModeReverse // a link without options leaves it out
	}
	method := t.Transport
	if t.Engine == model.TunnelEngineBackpack && t.Mode == model.TunnelModeDirect {
		method, _ = t.Options["carrier"].(string)
	}
	if t.Engine != engineID || t.Mode != m.Mode || method != m.Method || t.Name != tunnelName {
		return t, fmt.Errorf("the entry server prepared another tunnel than %s %s", m.Mode, m.Method)
	}
	t.Id = tunnelID
	return t, forwarder.Preflight(t)
}

// endpoints says where the entry reaches the exit's answering side, and which address beside loopback the exit
// has to answer at.
func endpoints(t model.ServerTunnel) (dial, door string) {
	switch t.Engine {
	case model.TunnelEngineBackpack:
		return backpack.RelayEndpoints(t)
	case model.TunnelEngineRakhsh:
		if rakhsh.IsDatagram(t.Transport) {
			listen, _, _ := strings.Cut(t.ForwardPorts[0], "=")
			return listen, ""
		}
	}
	return forwarder.RelayEndpoints(t)
}

// datagramsOnly says whether a tunnel carries UDP and no TCP, which BackPack's udp and Rakhsh's shabdiz ones do.
func datagramsOnly(t model.ServerTunnel) bool {
	switch t.Engine {
	case model.TunnelEngineBackpack:
		return t.Mode != model.TunnelModeDirect && t.Transport == "udp"
	case model.TunnelEngineRakhsh:
		return rakhsh.IsDatagram(t.Transport)
	}
	return false
}

// end is one running end of a test tunnel.
type end struct {
	sup  *engine.Supervisor
	dir  string
	log  *lastLines
	stop []func()
}

const helperWait = 3 * time.Minute

// startEnd runs the engine for t. A BackPack method that needs a helper program waits for its download.
func startEnd(ctx context.Context, e Engine, t model.ServerTunnel, waiting func()) (*end, error) {
	if tunnel.ListensOnPort(t) {
		if held := portcheck.Held(tunnel.PortNetwork(t), t.Port); held != nil {
			return nil, failure{CodePortBusy, held}
		}
	}
	deadline := time.Now().Add(helperWait)
	for t.Engine == model.TunnelEngineBackpack {
		err := backpack.HelperInstaller.Ensure(t)
		if err == nil {
			break
		}
		if !errors.Is(err, backpack.ErrHelperDownloading) || time.Now().After(deadline) {
			return nil, failure{CodeHelper, err}
		}
		waiting()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	root, err := os.MkdirTemp("", "dalan-linktest-")
	if err != nil {
		return nil, err
	}
	run := &end{dir: root, log: &lastLines{}}
	run.sup = e.Supervisor(e.Binary, filepath.Join(root, "tunnels"))
	run.sup.LogLine = func(_, line string) { run.log.add(line) }
	if err := run.sup.Reconcile([]model.ServerTunnel{t}); err != nil {
		run.close()
		return nil, failure{CodeStart, err}
	}
	return run, nil
}

func (r *end) close() {
	for _, stop := range slices.Backward(r.stop) {
		stop()
	}
	r.sup.StopAll()
	_ = os.RemoveAll(r.dir)
}

// answer opens what the entry measures against at the exit: the speed test's responder and a datagram echo.
func (r *end) answer(ctx context.Context, t model.ServerTunnel) error {
	dial, door := endpoints(t)
	ctx, cancel := context.WithCancel(ctx)
	r.stop = append(r.stop, cancel)
	if datagramsOnly(t) {
		server, _, err := certificates(t.UUID)
		if err != nil {
			return err
		}
		pc, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp", dial)
		if err != nil {
			return err
		}
		ln, err := listenStreams(ctx, pc, server)
		if err != nil {
			_ = pc.Close()
			return err
		}
		r.stop = append(r.stop, func() { _ = ln.Close(); _ = pc.Close() })
		go speedtest.ServeLink(ctx, ln)
		return nil
	}
	loopback := "127.0.0.1:" + strconv.Itoa(t.RelayPort)
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", loopback)
	if err != nil {
		return err
	}
	go speedtest.ServeLink(ctx, ln)
	if door == "" {
		return nil
	}
	doors := &carrier.Doors{}
	if err := doors.Sync([]carrier.Relay{{Listen: door, Dial: loopback}}); err != nil {
		return err
	}
	pc, err := carrier.ListenPacket(ctx, door)
	if err != nil {
		_ = doors.Sync(nil)
		return err
	}
	r.stop = append(r.stop, func() { _ = doors.Sync(nil); _ = pc.Close() })
	go echoPackets(pc)
	return nil
}

// Measuring one method takes about 13 seconds with its speed and 3 without.
var (
	readyWait  = 20 * time.Second
	speedPhase = 5 * time.Second
	speedWarm  = 1500 * time.Millisecond
)

// measure runs the entry's side of the test through the tunnel and reports each change of the row.
func measure(ctx context.Context, t model.ServerTunnel, speed bool, row LinkTestRow, report func(LinkTestRow)) (LinkTestRow, error) {
	dial, door := endpoints(t)
	cfg := speedtest.Config{
		LinkAddr: dial, PingSamples: 10, Phase: speedPhase, Warmup: speedWarm, Connections: 8,
		ReadyWait: readyWait, PingOnly: true,
	}
	var streams *streamDialer
	if datagramsOnly(t) {
		_, client, err := certificates(t.UUID)
		if err != nil {
			return row, err
		}
		streams = &streamDialer{addr: dial, conf: client}
		defer streams.close()
		cfg.Dial = streams.dial
	}
	steps := map[speedtest.SpeedtestPhase]string{
		speedtest.PhaseConnect: StepConnect, speedtest.PhasePing: StepPing,
		speedtest.PhaseDownload: StepDownload, speedtest.PhaseUpload: StepUpload,
	}
	onUpdate := func(u speedtest.Update) {
		row.Step, row.Mbps, row.Bytes = steps[u.Phase], u.Mbps, u.Bytes
		if u.PingMs > 0 {
			row.PingMs = u.PingMs
		}
		if u.DownMbps > 0 {
			row.DownMbps = u.DownMbps
		}
		report(row)
	}
	res, err := speedtest.Run(ctx, cfg, onUpdate)
	if err != nil {
		return row, err
	}
	row.PingMs, row.JitterMs = res.PingMs, res.JitterMs

	row.Step = StepLoss
	report(row)
	if loss, err := lossOf(ctx, t, streams, door); err == nil {
		row.LossPct = loss
	}
	if !speed {
		return row, ctx.Err()
	}
	cfg.PingOnly, cfg.PingSamples = false, 1
	res, err = speedtest.Run(ctx, cfg, func(u speedtest.Update) {
		if u.Phase == speedtest.PhaseDownload || u.Phase == speedtest.PhaseUpload {
			onUpdate(u)
		}
	})
	row.DownMbps, row.UpMbps, row.Bytes, row.Mbps = res.DownMbps, res.UpMbps, res.Bytes, 0
	return row, err
}

var errLossHidden = errors.New("the method sends lost packets again by itself")

func lossOf(ctx context.Context, t model.ServerTunnel, streams *streamDialer, door string) (float64, error) {
	if streams != nil {
		conn, err := streams.connect(ctx)
		if err != nil {
			return 0, err
		}
		return measureLoss(ctx, quicPackets{conn})
	}
	if door == "" {
		return 0, errLossHidden
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", door)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	return measureLoss(ctx, udpPackets{conn})
}

// codeOf turns an error into the word the panel translates and the detail beside it.
func codeOf(err error) string {
	var f failure
	if errors.As(err, &f) {
		return f.code
	}
	switch speedtest.CodeOf(err) {
	case speedtest.CodeNoAnswer, speedtest.CodeTimeout:
		return CodeNoAnswer
	case speedtest.CodeNoData:
		return CodeNoData
	}
	return CodeOther
}

var (
	complaints = regexp.MustCompile(`(?i)error|fail|refused|denied|unable|cannot|timeout|timed out|invalid|closed|panic|fatal`)
	timestamps = regexp.MustCompile(`^\d{1,4}[-/]\w{2,3}([-/]\d{2})?[T ]\d{2}:\d{2}:\d{2}(\.\d+)?Z?\s*`)
)

// lastLines keeps what an engine said last, and its last complaint, to show beside a method that failed.
type lastLines struct {
	mu              sync.Mutex
	last, complaint string
}

func (l *lastLines) add(line string) {
	line = timestamps.ReplaceAllString(line, "")
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last = line
	if complaints.MatchString(line) {
		l.complaint = line
	}
}

func (l *lastLines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.complaint != "" {
		return l.complaint
	}
	return l.last
}
