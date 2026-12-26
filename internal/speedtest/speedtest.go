// Package speedtest measures this machine's ping, download and upload against a speedtest.net server,
// or against the exit end of a tunnel.
package speedtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	defaultServersURL = "https://www.speedtest.net/api/js/servers"
	downloadFile      = "random4000x4000.jpg"
	uploadChunk       = 64 << 10
	uploadBody        = 8 << 20
	tick              = 200 * time.Millisecond
	liveWindow        = time.Second
	probeTimeout      = 4 * time.Second
	userAgent         = "Mozilla/5.0 (compatible; dalan-speedtest)"
)

// Phase names the stage a run is in.
type SpeedtestPhase string

const (
	PhaseServers  SpeedtestPhase = "servers"
	PhaseConnect  SpeedtestPhase = "connect"
	PhaseSelect   SpeedtestPhase = "select"
	PhasePing     SpeedtestPhase = "ping"
	PhaseDownload SpeedtestPhase = "download"
	PhaseUpload   SpeedtestPhase = "upload"
)

// Config tunes a run; DefaultConfig holds the production values.
type Config struct {
	ServersURL   string
	AllowPrivate bool
	PingSamples  int
	Phase        time.Duration
	Warmup       time.Duration
	Connections  int
	Candidates   int
	// Dial, when set, carries every connection (for example through a tunnel); the far end then refuses internal targets.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// LinkAddr, when set, measures the link to the responder at this address (dialed through Dial) and
	// leaves speedtest.net out, so the result is the speed of the path to that end.
	LinkAddr string
	// ReadyWait is how long a link may take to answer for the first time; 0 is the time a new tunnel needs.
	ReadyWait time.Duration
	// PingOnly ends the run after the ping, so it uses next to no data.
	PingOnly bool
}

// DefaultConfig is what the panel runs with.
func DefaultConfig() Config {
	return Config{
		ServersURL: defaultServersURL, PingSamples: 10, Phase: 10 * time.Second,
		Warmup: 2 * time.Second, Connections: 8, Candidates: 5,
	}
}

// SpeedtestServer is the speedtest.net host a run measured against.
type SpeedtestServer struct {
	ID       string  `json:"id" example:"1234"`
	Name     string  `json:"name" example:"Frankfurt"`
	Sponsor  string  `json:"sponsor" example:"Example ISP"`
	Country  string  `json:"country" example:"Germany"`
	Host     string  `json:"host" example:"speedtest.example.de:8080"`
	Distance float64 `json:"distance" example:"12.5"`

	url string
}

// Update is a progress report: Mbps is the live rate while a speed phase runs. Server is set once the
// server is known, and DownMbps once the download has finished, so a reader can show both while the upload runs.
type Update struct {
	Phase    SpeedtestPhase
	Progress float64
	Mbps     float64
	PingMs   float64
	Server   SpeedtestServer
	DownMbps float64
	// Bytes is the data moved so far in this run, both ways.
	Bytes int64
}

// SpeedtestResult is one run. DownPingMs and UpPingMs are the ping while the line was full; Bytes is the data it used.
type SpeedtestResult struct {
	Server     SpeedtestServer `json:"server"`
	PingMs     float64         `json:"pingMs" example:"96.2"`
	JitterMs   float64         `json:"jitterMs" example:"2.1"`
	DownMbps   float64         `json:"downMbps" example:"212.6"`
	UpMbps     float64         `json:"upMbps" example:"88.9"`
	DownPingMs float64         `json:"downPingMs" example:"121.4"`
	UpPingMs   float64         `json:"upPingMs" example:"118.7"`
	Bytes      int64           `json:"bytes" example:"376800000"`
	At         int64           `json:"at" example:"1795000000000"`
}

// Code says why a run failed in a word the panel can translate.
type SpeedtestCode string

const (
	CodeServerList SpeedtestCode = "serverList"
	CodeNoServer   SpeedtestCode = "noServer"
	CodeNoAnswer   SpeedtestCode = "noAnswer"
	CodeNoData     SpeedtestCode = "noData"
	CodeStopped    SpeedtestCode = "stopped"
	CodeTimeout    SpeedtestCode = "timeout"
	CodeOther      SpeedtestCode = "other"
)

type failure struct {
	code SpeedtestCode
	err  error
}

func (f failure) Error() string { return f.err.Error() }
func (f failure) Unwrap() error { return f.err }

// CodeOf names the reason behind an error of Run; an error Run did not classify is CodeOther.
func CodeOf(err error) SpeedtestCode {
	var f failure
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded) && !errors.As(err, &f):
		return CodeTimeout
	case errors.Is(err, context.Canceled):
		return CodeStopped
	case errors.Is(err, ErrNoAnswer):
		return CodeNoAnswer
	case errors.As(err, &f):
		return f.code
	}
	return CodeOther
}

var errNoServer = failure{CodeNoServer, errors.New("no usable speedtest server")}

// target is one end a run can measure against.
type target struct {
	server         SpeedtestServer
	download       worker
	upload         worker
	ping           func(ctx context.Context) (float64, error)
	idlePings      []float64
	releasePingers func()
}

// Run measures against the closest responsive server, or the exit end of a link; onUpdate may be nil. When a
// later phase fails, the result still holds what the earlier ones measured.
func Run(ctx context.Context, cfg Config, onUpdate func(Update)) (SpeedtestResult, error) {
	cfg = normalize(cfg)
	var mu sync.Mutex
	emit := func(u Update) {
		if onUpdate != nil {
			mu.Lock()
			defer mu.Unlock()
			onUpdate(u)
		}
	}
	connect := connectServer
	if cfg.LinkAddr != "" {
		connect = connectLink
	}
	to, err := connect(ctx, cfg, emit)
	if err != nil {
		return SpeedtestResult{}, err
	}
	defer to.releasePingers()

	res := SpeedtestResult{Server: to.server, PingMs: slices.Min(to.idlePings), JitterMs: jitter(to.idlePings), At: time.Now().UnixMilli()}
	if cfg.PingOnly {
		return res, nil
	}
	emit(Update{Phase: PhaseDownload})
	down, err := measure(ctx, cfg, PhaseDownload, to.download, to.ping, emit, 0)
	res.DownMbps, res.DownPingMs, res.Bytes = down.mbps, down.pingMs, down.bytes
	if err != nil {
		return res, err
	}
	settle(ctx, to.ping, res.PingMs, settleLimit)
	emit(Update{Phase: PhaseUpload, DownMbps: res.DownMbps})
	up, err := measure(ctx, cfg, PhaseUpload, to.upload, to.ping, emit, res.Bytes)
	res.UpMbps, res.UpPingMs = up.mbps, up.pingMs
	res.Bytes += up.bytes
	res.At = time.Now().UnixMilli()
	return res, err
}

// connectServer picks a speedtest.net host and measures the idle ping to it.
func connectServer(ctx context.Context, cfg Config, emit func(Update)) (target, error) {
	client := newClient(cfg, cfg.AllowPrivate)
	directory := newClient(cfg, true)
	defer directory.CloseIdleConnections()

	emit(Update{Phase: PhaseServers})
	servers, err := fetchServers(ctx, directory, cfg)
	if err != nil {
		if ctx.Err() != nil {
			return target{}, ctx.Err()
		}
		return target{}, failure{CodeServerList, fmt.Errorf("could not get the server list from speedtest.net: %w", err)}
	}
	emit(Update{Phase: PhaseSelect})
	best, err := pickServer(ctx, client, servers)
	if err != nil {
		return target{}, err
	}
	emit(Update{Phase: PhasePing, Server: best})
	samples, err := pingSamples(ctx, client, best, cfg.PingSamples, func(ms float64) {
		emit(Update{Phase: PhasePing, PingMs: ms})
	})
	if err != nil {
		return target{}, err
	}
	// The pings under load use their own connections, or they would wait behind the transfer's requests.
	pinger := newClient(cfg, cfg.AllowPrivate)
	return target{
		server: best, idlePings: samples,
		download: downloadWorker(client, best), upload: uploadWorker(client, best),
		ping:           func(ctx context.Context) (float64, error) { return probe(ctx, pinger, best) },
		releasePingers: func() { client.CloseIdleConnections(); pinger.CloseIdleConnections() },
	}, nil
}

func normalize(cfg Config) Config {
	if cfg.ServersURL == "" {
		cfg.ServersURL = defaultServersURL
	}
	if cfg.PingSamples < 1 {
		cfg.PingSamples = 1
	}
	if cfg.Connections < 1 {
		cfg.Connections = 1
	}
	if cfg.Candidates < 1 {
		cfg.Candidates = 1
	}
	if cfg.Phase <= 0 {
		cfg.Phase = 10 * time.Second
	}
	if cfg.Warmup < 0 || cfg.Warmup >= cfg.Phase {
		cfg.Warmup = cfg.Phase / 4
	}
	if cfg.ReadyWait <= 0 {
		cfg.ReadyWait = linkReadyWait
	}
	return cfg
}

// newClient guards test-server connections so a listed server cannot point the panel at an internal address.
func newClient(cfg Config, allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: probeTimeout}
	if !allowPrivate && cfg.Dial == nil {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil {
				return err
			}
			if isInternal(ip.Unmap()) {
				return fmt.Errorf("refusing to connect to internal address %s", ip)
			}
			return nil
		}
	}
	dial := dialer.DialContext
	if cfg.Dial != nil {
		dial = cfg.Dial
	}
	return &http.Client{Transport: &http.Transport{
		DialContext: dial, DisableCompression: true,
		MaxIdleConnsPerHost: 16, TLSHandshakeTimeout: probeTimeout,
	}}
}

func isInternal(ip netip.Addr) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified()
}

type listEntry struct {
	URL      string  `json:"url"`
	Name     string  `json:"name"`
	Country  string  `json:"country"`
	Sponsor  string  `json:"sponsor"`
	ID       string  `json:"id"`
	Host     string  `json:"host"`
	Distance float64 `json:"distance"`
}

func fetchServers(ctx context.Context, client *http.Client, cfg Config) ([]SpeedtestServer, error) {
	u, err := url.Parse(cfg.ServersURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("engine", "js")
	q.Set("limit", strconv.Itoa(cfg.Candidates*4))
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	var entries []listEntry
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&entries); err != nil {
		return nil, err
	}
	servers := make([]SpeedtestServer, 0, len(entries))
	for _, e := range entries {
		su, err := url.Parse(e.URL)
		if err != nil || (su.Scheme != "http" && su.Scheme != "https") || su.Host == "" {
			continue
		}
		servers = append(servers, SpeedtestServer{
			ID: e.ID, Name: e.Name, Sponsor: e.Sponsor, Country: e.Country,
			Host: e.Host, Distance: e.Distance, url: e.URL,
		})
	}
	return servers, nil
}

// fileURL points at a file served next to the upload endpoint, with a cache buster.
func (s SpeedtestServer) fileURL(name string) string {
	u, err := url.Parse(s.url)
	if err != nil {
		return ""
	}
	u.Path = path.Join(path.Dir(u.Path), name)
	u.RawQuery = "x=" + strconv.FormatInt(time.Now().UnixNano(), 10)
	return u.String()
}

func probe(ctx context.Context, client *http.Client, s SpeedtestServer) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.fileURL("latency.txt"), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if _, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10)); err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("status %d", resp.StatusCode)
	}
	return float64(time.Since(start).Microseconds()) / 1000, nil
}

// pickServer probes every listed server at once and takes the one that answers quickest.
func pickServer(ctx context.Context, client *http.Client, servers []SpeedtestServer) (SpeedtestServer, error) {
	took := make([]float64, len(servers))
	var wg sync.WaitGroup
	for i, s := range servers {
		wg.Go(func() {
			took[i] = math.Inf(1)
			if ms, err := probe(ctx, client, s); err == nil {
				took[i] = ms
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return SpeedtestServer{}, ctx.Err()
	}
	best := -1
	for i, ms := range took {
		if !math.IsInf(ms, 1) && (best < 0 || ms < took[best]) {
			best = i
		}
	}
	if best < 0 {
		return SpeedtestServer{}, errNoServer
	}
	return servers[best], nil
}

func pingSamples(ctx context.Context, client *http.Client, s SpeedtestServer, n int, each func(float64)) ([]float64, error) {
	samples := make([]float64, 0, n)
	for len(samples) < n {
		ms, err := probe(ctx, client, s)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, failure{CodeNoServer, fmt.Errorf("ping to %s failed: %w", s.Host, err)}
		}
		samples = append(samples, ms)
		each(ms)
	}
	return samples, nil
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	return slices.Sorted(slices.Values(v))[len(v)/2]
}

// jitter is the mean absolute difference between neighbouring ping samples.
func jitter(samples []float64) float64 {
	if len(samples) < 2 {
		return 0
	}
	var sum float64
	for i := 1; i < len(samples); i++ {
		sum += math.Abs(samples[i] - samples[i-1])
	}
	return sum / float64(len(samples)-1)
}

// worker moves bytes until its context ends, adding each chunk to moved.
type worker func(ctx context.Context, moved *atomic.Int64)

func downloadWorker(client *http.Client, s SpeedtestServer) worker {
	return func(ctx context.Context, moved *atomic.Int64) {
		buf := make([]byte, 64<<10)
		for ctx.Err() == nil {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.fileURL(downloadFile), nil)
			if err != nil {
				return
			}
			req.Header.Set("User-Agent", userAgent)
			resp, err := client.Do(req)
			if err != nil {
				pause(ctx)
				continue
			}
			if resp.StatusCode != http.StatusOK {
				resp.Body.Close()
				pause(ctx)
				continue
			}
			for {
				n, err := resp.Body.Read(buf)
				moved.Add(int64(n))
				if err != nil {
					break
				}
			}
			resp.Body.Close()
		}
	}
}

// countingBody yields random-looking bytes and counts what the transport pulls from it.
type countingBody struct {
	chunk []byte
	left  int
	moved *atomic.Int64
}

func (b *countingBody) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, io.EOF
	}
	n := min(len(p), len(b.chunk), b.left)
	copy(p, b.chunk[:n])
	b.left -= n
	b.moved.Add(int64(n))
	return n, nil
}

func uploadWorker(client *http.Client, s SpeedtestServer) worker {
	chunk := randomChunk()
	return func(ctx context.Context, moved *atomic.Int64) {
		for ctx.Err() == nil {
			body := &countingBody{chunk: chunk, left: uploadBody, moved: moved}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, body)
			if err != nil {
				return
			}
			req.ContentLength = uploadBody
			req.Header.Set("User-Agent", userAgent)
			req.Header.Set("Content-Type", "application/octet-stream")
			resp, err := client.Do(req)
			if err != nil {
				pause(ctx)
				continue
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
			resp.Body.Close()
		}
	}
}

func pause(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(100 * time.Millisecond):
	}
}

type measured struct {
	mbps, pingMs float64
	bytes        int64
}

// measure runs cfg.Connections workers for cfg.Phase and reports the rate after the warm-up, with the ping
// taken beside them while the line is full. used is what the run moved before this phase.
func measure(ctx context.Context, cfg Config, phase SpeedtestPhase, run worker, ping func(context.Context) (float64, error),
	emit func(Update), used int64,
) (measured, error) {
	phaseCtx, cancel := context.WithTimeout(ctx, cfg.Phase)
	defer cancel()
	var moved atomic.Int64
	var wg sync.WaitGroup
	for range cfg.Connections {
		wg.Go(func() { run(phaseCtx, &moved) })
	}
	var pings []float64
	wg.Go(func() { pings = loadedPings(phaseCtx, ping) })

	start := time.Now()
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	recent := []reading{{start, 0}}
	var warm reading
loop:
	for {
		select {
		case <-phaseCtx.Done():
			break loop
		case now := <-ticker.C:
			total := moved.Load()
			recent = append(recent, reading{now, total})
			for now.Sub(recent[0].at) > liveWindow && len(recent) > 2 {
				recent = recent[1:]
			}
			emit(Update{
				Phase: phase, Progress: math.Min(1, now.Sub(start).Seconds()/cfg.Phase.Seconds()),
				Mbps: mbps(total-recent[0].bytes, now.Sub(recent[0].at)), Bytes: used + total,
			})
			if warm.at.IsZero() && now.Sub(start) >= cfg.Warmup {
				warm = reading{now, total}
			}
		}
	}
	end, total := time.Now(), moved.Load()
	wg.Wait()
	out := measured{pingMs: median(pings), bytes: total}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if warm.at.IsZero() {
		warm.at = start
	}
	if total <= warm.bytes {
		return out, failure{CodeNoData, fmt.Errorf("the %s moved no data", phase)}
	}
	out.mbps = mbps(total-warm.bytes, end.Sub(warm.at))
	return out, nil
}

const settleLimit = 5 * time.Second

// settle waits until the ping is near its idle value again: a tunnel can hold seconds of the download in its
// buffers, and an upload that starts behind them measures nothing.
func settle(ctx context.Context, ping func(context.Context) (float64, error), idle float64, limit time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for ctx.Err() == nil {
		if ms, err := ping(ctx); err == nil && ms <= 2*idle+20 {
			return
		}
		pause(ctx)
	}
}

type reading struct {
	at    time.Time
	bytes int64
}

func loadedPings(ctx context.Context, ping func(context.Context) (float64, error)) []float64 {
	var got []float64
	for ctx.Err() == nil {
		if ms, err := ping(ctx); err == nil {
			got = append(got, ms)
		}
		pause(ctx)
	}
	return got
}

func mbps(bytes int64, d time.Duration) float64 {
	if d <= 0 {
		return 0
	}
	return float64(bytes) * 8 / d.Seconds() / 1e6
}

func randomChunk() []byte {
	chunk := make([]byte, uploadChunk)
	x := uint64(time.Now().UnixNano()) | 1
	for i := range chunk {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		chunk[i] = byte(x)
	}
	return chunk
}
