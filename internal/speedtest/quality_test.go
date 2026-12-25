package speedtest

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// firstByteConn gives back the command byte a test already looked at.
type firstByteConn struct {
	net.Conn
	io.Reader
}

func (c firstByteConn) Read(p []byte) (int, error) { return c.Reader.Read(p) }

// exitThatRefuses is a real responder that hangs up on the listed commands once it has
// answered allowed of them, as an older or broken exit end would.
func exitThatRefuses(t *testing.T, commands string, allowed int32) string {
	t.Helper()
	var asked atomic.Int32
	return listenAndHandle(t, func(c net.Conn) {
		var cmd [1]byte
		if _, err := io.ReadFull(c, cmd[:]); err != nil || (strings.Contains(commands, string(cmd[:])) && asked.Add(1) > allowed) {
			c.Close()
			return
		}
		serveLinkConn(context.Background(), firstByteConn{c, io.MultiReader(strings.NewReader(string(cmd[:])), c)})
	})
}

// bufferingTunnel takes everything it is sent at once and hands it on at bytesPerSecond, as a tunnel with
// deep buffers does.
func bufferingTunnel(t *testing.T, exit string, bytesPerSecond int) string {
	t.Helper()
	return listenAndHandle(t, func(entry net.Conn) {
		defer entry.Close()
		far, err := net.Dial("tcp", exit)
		if err != nil {
			return
		}
		defer far.Close()
		go func() { _, _ = io.Copy(entry, far); entry.Close() }()
		queue := make(chan []byte, 1<<16)
		go func() {
			defer close(queue)
			for {
				b := make([]byte, 4<<10)
				n, err := entry.Read(b)
				if err != nil {
					return
				}
				select {
				case queue <- b[:n]:
				case <-time.After(5 * time.Second):
					return
				}
			}
		}()
		for b := range queue {
			time.Sleep(time.Duration(len(b)) * time.Second / time.Duration(bytesPerSecond))
			if _, err := far.Write(b); err != nil {
				return
			}
		}
	})
}

func TestUploadIsWhatReachedTheExitEndNotWhatTheTunnelBuffered(t *testing.T) {
	const perConnection = 500_000
	cfg := linkConfig(bufferingTunnel(t, startResponder(t), perConnection), nil)
	cfg.Phase = time.Second

	res, err := Run(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	limit := float64(perConnection*cfg.Connections) * 8 / 1e6
	if res.UpMbps <= 0 || res.UpMbps > limit*1.5 {
		t.Fatalf("upload = %.1f Mbps, the tunnel carries at most %.1f", res.UpMbps, limit)
	}
}

func TestAnExitEndOlderThanTheCountedUploadIsStillMeasured(t *testing.T) {
	res, err := Run(context.Background(), linkConfig(exitThatRefuses(t, "U", 0), nil), nil)
	if err != nil || res.UpMbps <= 0 || res.DownMbps <= 0 {
		t.Fatalf("result = %+v, err = %v, want both speeds from an exit end without the new command", res, err)
	}
}

func TestAFailedUploadKeepsThePingAndTheDownload(t *testing.T) {
	res, err := Run(context.Background(), linkConfig(exitThatRefuses(t, "U", 1), nil), nil)

	if CodeOf(err) != CodeNoData {
		t.Fatalf("code = %q (%v), want %q", CodeOf(err), err, CodeNoData)
	}
	if res.PingMs <= 0 || res.DownMbps <= 0 || res.UpMbps != 0 {
		t.Fatalf("result = %+v, want the ping and the download that were measured", res)
	}
}

func TestARunReportsThePingUnderLoadAndTheDataItUsed(t *testing.T) {
	var live int64
	res, err := Run(context.Background(), linkConfig(startResponder(t), nil), func(u Update) { live = max(live, u.Bytes) })
	if err != nil {
		t.Fatal(err)
	}
	if res.DownPingMs <= 0 || res.UpPingMs <= 0 {
		t.Fatalf("pings under load = %v and %v, want both measured", res.DownPingMs, res.UpPingMs)
	}
	if live <= 0 || res.Bytes < live {
		t.Fatalf("data used = %d, the last live report said %d", res.Bytes, live)
	}
}

func TestWaitingForTheExitEndIsItsOwnPhaseWithProgress(t *testing.T) {
	var waited float64
	pinged := false
	_, err := Run(context.Background(), linkConfig("127.0.0.1:1", nil), func(u Update) {
		if u.Phase == PhaseConnect {
			waited = u.Progress
		}
		pinged = pinged || u.Phase == PhasePing
	})
	if CodeOf(err) != CodeNoAnswer {
		t.Fatalf("code = %q (%v), want %q", CodeOf(err), err, CodeNoAnswer)
	}
	if pinged || waited <= 0.5 || waited > 1 {
		t.Fatalf("pinged = %v, last progress = %v; want only the wait, close to its end", pinged, waited)
	}
}

func TestAnErrorPageIsNotCountedAsDownload(t *testing.T) {
	good := newFakeServer(t, 0)
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".jpg") {
			http.Error(w, strings.Repeat("busy", 4096), http.StatusServiceUnavailable)
			return
		}
		good.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(broken.Close)
	entry := good.entry("1")
	entry["url"] = broken.URL + "/speedtest/upload.php"

	res, err := Run(context.Background(), fastConfig(listServer(t, http.StatusOK, entry)), nil)

	if CodeOf(err) != CodeNoData || res.DownMbps != 0 {
		t.Fatalf("download = %v, code = %q (%v); want no data", res.DownMbps, CodeOf(err), err)
	}
}

func TestServersAreProbedTogether(t *testing.T) {
	var entries []map[string]any
	for _, id := range []string{"1", "2", "3", "4", "5", "6", "7", "8"} {
		entries = append(entries, newFakeServer(t, 200*time.Millisecond).entry(id))
	}
	list := listServer(t, http.StatusOK, entries...)
	var selecting, pinging time.Time
	cfg := fastConfig(list)
	cfg.PingSamples = 1
	if _, err := Run(context.Background(), cfg, func(u Update) {
		if u.Phase == PhaseSelect && selecting.IsZero() {
			selecting = time.Now()
		}
		if u.Phase == PhasePing && pinging.IsZero() {
			pinging = time.Now()
		}
	}); err != nil {
		t.Fatal(err)
	}
	if took := pinging.Sub(selecting); took > 800*time.Millisecond {
		t.Fatalf("choosing between 8 servers took %v, one after the other is 1.6s", took)
	}
}

func TestWhyARunFailedHasACode(t *testing.T) {
	stopped, stop := context.WithCancel(context.Background())
	stop()
	late, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	inside := newFakeServer(t, 0)
	private := fastConfig(listServer(t, http.StatusOK, inside.entry("9")))
	private.AllowPrivate = false
	link := linkConfig(startResponder(t), nil)
	for name, tc := range map[string]struct {
		ctx  context.Context
		cfg  Config
		want SpeedtestCode
	}{
		"no server list": {context.Background(), fastConfig(listServer(t, http.StatusServiceUnavailable)), CodeServerList},
		"no server":      {context.Background(), private, CodeNoServer},
		"stopped":        {stopped, link, CodeStopped},
		"too long":       {late, link, CodeTimeout},
	} {
		if _, err := Run(tc.ctx, tc.cfg, nil); CodeOf(err) != tc.want {
			t.Errorf("%s: code = %q (%v), want %q", name, CodeOf(err), err, tc.want)
		}
	}
}
