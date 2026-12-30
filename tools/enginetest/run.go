package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
)

const (
	slot        = 65 * time.Second // one engine; both servers follow the clock, so nothing has to tell them apart
	slotWork    = 60 * time.Second // the engine is stopped here, so the port is free for the next
	connectWait = 15 * time.Second
	statusFile  = "status.json"
	logTail     = 600
)

// turn is one engine's place in the timetable.
type turn struct {
	engine string
	round  int
	at     time.Time
}

func timetable(engines []string, rounds int, start time.Time) []turn {
	var all []turn
	for r := range rounds {
		for i, e := range engines {
			all = append(all, turn{e, r + 1, start.Add(time.Duration(r*len(engines)+i) * slot)})
		}
	}
	return all
}

// run plays one side of the whole timetable. Turns that began before it was started are left out.
func run(ctx context.Context, p Plan, side string, turns []turn, out io.Writer) error {
	for _, t := range turns {
		if time.Since(t.at) > 2*time.Second {
			fmt.Fprintf(os.Stderr, "%s round %d: too late, left out\n", t.engine, t.round)
			continue
		}
		select {
		case <-time.After(time.Until(t.at)):
		case <-ctx.Done():
			return ctx.Err()
		}
		fmt.Fprintf(os.Stderr, "%s  round %d  %s\n", time.Now().UTC().Format("15:04:05"), t.round, t.engine)
		r, err := play(ctx, p, side, t)
		if err != nil {
			r.Log = strings.TrimSpace(err.Error() + "\n" + r.Log)
		}
		if err := json.NewEncoder(out).Encode(r); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func play(ctx context.Context, p Plan, side string, t turn) (Result, error) {
	r := newResult(t.engine, t.round)
	ctx, cancel := context.WithDeadline(ctx, t.at.Add(slotWork))
	defer cancel()
	work, err := os.MkdirTemp("", "enginetest-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(work)
	args, err := p.command(t.engine, side, work)
	if err != nil {
		return r, err
	}
	call := caller{addr: fmt.Sprintf("127.0.0.1:%d", entryPort), secret: p.Secret}
	straight := t.engine == noTunnel || t.engine == noTunnelBBR
	if t.engine == noTunnelBBR {
		call.control = useBBR
	}
	if side == sideAbroad {
		at := fmt.Sprintf("127.0.0.1:%d", exitPort)
		if straight {
			at = fmt.Sprintf("0.0.0.0:%d", p.Port)
		}
		ln, err := (&net.ListenConfig{Control: call.control}).Listen(ctx, "tcp", at)
		if err != nil {
			return r, err
		}
		defer ln.Close()
		go serve(ln, p.Secret)
	} else if straight {
		call.addr = net.JoinHostPort(p.Abroad, strconv.Itoa(p.Port))
	}
	block := func() {}
	if t.engine == dalanFailover && side == sideIran {
		d, err := openDoor(ctx, fmt.Sprintf("0.0.0.0:%d", p.Port), fmt.Sprintf("127.0.0.1:%d", backPort))
		if err != nil {
			return r, err
		}
		defer d.close()
		block = d.block
	}
	keep := startKeeper(ctx, args, work)
	if side == sideAbroad {
		<-ctx.Done()
	} else if start := time.Now(); call.connect(start.Add(connectWait)) {
		r.Connected, r.ReadySec = true, round1(time.Since(start).Seconds())
		if t.engine == dalanFailover {
			call.failover(&r, block)
		} else {
			call.measure(&r, p.MaxMB)
		}
		r.Way, r.LimitKB = dalanSays(filepath.Join(work, statusFile))
	}
	cancel()
	var text string
	r.CPUSec, r.MemoryMB, text = keep.stop()
	if !r.Connected {
		r.Log = p.hide(text)
	}
	return r, nil
}

func dalanSays(file string) (way string, limitKB int64) {
	var s dalan.DalanStatus
	b, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(b, &s) != nil {
		return "", 0
	}
	return "sending " + s.Sending + ", receiving " + s.Receiving, s.LimitKB
}

// hide takes what must not be in a report out of an engine's log.
func (p Plan) hide(text string) string {
	return strings.NewReplacer(p.Secret, "<secret>", p.Iran, "<iran>", p.Abroad, "<abroad>", p.Domain, "<domain>").Replace(text)
}

// keeper runs one engine and starts it again when it stops, as a panel does.
type keeper struct {
	done   chan struct{}
	log    bytes.Buffer
	cpu    time.Duration
	memory int64
}

func startKeeper(ctx context.Context, args []string, work string) *keeper {
	k := &keeper{done: make(chan struct{})}
	if args == nil {
		close(k.done)
		return k
	}
	go func() {
		defer close(k.done)
		for ctx.Err() == nil {
			cmd := exec.CommandContext(ctx, args[0], args[1:]...)
			cmd.Dir, cmd.Stdout, cmd.Stderr = work, &k.log, &k.log
			cmd.WaitDelay = time.Second
			cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
			err := cmd.Run()
			if s := cmd.ProcessState; s != nil {
				k.cpu += s.UserTime() + s.SystemTime()
				if u, ok := s.SysUsage().(*syscall.Rusage); ok {
					k.memory = max(k.memory, u.Maxrss>>10)
				}
			}
			if ctx.Err() == nil {
				fmt.Fprintln(&k.log, "the engine stopped:", err)
				select {
				case <-time.After(time.Second):
				case <-ctx.Done():
				}
			}
		}
	}()
	return k
}

func (k *keeper) stop() (cpuSec float64, memoryMB int64, tail string) {
	<-k.done
	text := k.log.String()
	return round1(k.cpu.Seconds()), k.memory, text[max(0, len(text)-logTail):]
}

// door stands on the HTTPS port in the failover test. Once blocked, it lets nothing through but closes nothing
// either, which is how a filter looks; the server's firewall stays as it is.
type door struct {
	ln      net.Listener
	blocked atomic.Bool
	mu      sync.Mutex
	open    []net.Conn
}

func openDoor(ctx context.Context, listen, target string) (*door, error) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", listen)
	if err != nil {
		return nil, err
	}
	d := &door{ln: ln}
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			d.keep(in)
			if d.blocked.Load() {
				continue
			}
			go func() {
				out, err := (&net.Dialer{}).DialContext(ctx, "tcp", target)
				if err != nil {
					in.Close()
					return
				}
				d.keep(out)
				go d.pass(in, out)
				d.pass(out, in)
			}()
		}
	}()
	return d, nil
}

func (d *door) keep(c net.Conn) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.open = append(d.open, c)
}

func (d *door) pass(from, to net.Conn) {
	buf := make([]byte, chunk)
	for {
		n, err := from.Read(buf)
		if d.blocked.Load() {
			return
		}
		if n > 0 {
			if _, werr := to.Write(buf[:n]); werr != nil {
				err = errors.Join(err, werr)
			}
		}
		if err != nil {
			from.Close()
			to.Close()
			return
		}
	}
}

func (d *door) block() { d.blocked.Store(true) }

func (d *door) close() {
	d.ln.Close()
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.open {
		c.Close()
	}
}
