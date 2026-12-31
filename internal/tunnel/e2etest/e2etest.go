//go:build linux

// Package e2etest runs both ends of a tunnel on a real engine, each in a network namespace of its own.
package e2etest

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/engine"
)

// EntryIP and ExitIP are the public addresses of the two servers.
const (
	EntryIP = "192.0.2.1"
	ExitIP  = "192.0.2.2"
)

func run(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(context.Background(), args[0], args[1:]...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// TwoServers joins two network namespaces with a cable and returns their names.
func TwoServers(t *testing.T, id string) (entry, exit string) {
	t.Helper()
	entry, exit = "dlen"+id, "dlex"+id
	for _, ns := range []string{entry, exit} {
		run(t, "ip", "netns", "add", ns)
		t.Cleanup(func() { _ = exec.CommandContext(context.Background(), "ip", "netns", "del", ns).Run() })
		run(t, "ip", "-n", ns, "link", "set", "lo", "up")
	}
	run(t, "ip", "link", "add", "v"+entry, "netns", entry, "type", "veth", "peer", "name", "v"+exit, "netns", exit)
	run(t, "ip", "-n", entry, "addr", "add", EntryIP+"/24", "dev", "v"+entry)
	run(t, "ip", "-n", exit, "addr", "add", ExitIP+"/24", "dev", "v"+exit)
	run(t, "ip", "-n", entry, "link", "set", "v"+entry, "up")
	run(t, "ip", "-n", exit, "link", "set", "v"+exit, "up")
	return entry, exit
}

// Start runs one end of a tunnel in a namespace with the files, commands and environment its supervisor uses.
func Start(t *testing.T, ns string, sup *engine.Supervisor, tun model.ServerTunnel) *bytes.Buffer {
	t.Helper()
	text, err := sup.Render(tun)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	if sup.Files != nil {
		if files, err = sup.Files(tun); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(sup.Dir, tun.FileName()+".toml")
	if sup.Ext != "" {
		config = filepath.Join(sup.Dir, tun.FileName()+sup.Ext)
	}
	write := func(path, content string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(config, text)
	for suffix, content := range files {
		write(filepath.Join(sup.Dir, tun.FileName()+suffix), content)
	}
	inside := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(context.Background(), "ip", append([]string{"netns", "exec", ns}, args...)...)
		cmd.Env = append(os.Environ(), sup.Env...)
		return cmd
	}
	if sup.Before != nil {
		if out, err := inside(append([]string{"bash"}, sup.Before(tun.FileName())...)...).CombinedOutput(); err != nil {
			t.Fatalf("up: %v\n%s", err, out)
		}
	}
	cmd := inside(append([]string{sup.Binary}, sup.Args(config)...)...)
	log := &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return log
}

const answerer = `
import socket,sys
h,p=sys.argv[1].rsplit(":",1)
s=socket.socket(); s.setsockopt(0,15,1); s.setsockopt(1,2,1); s.bind((h,int(p))); s.listen()
while True:
    c,_=s.accept(); c.sendall(b"exit:"+c.recv(64)); c.close()
`

const asker = `
import socket,sys
h,p=sys.argv[1].rsplit(":",1)
s=socket.create_connection((h,int(p)),3); s.settimeout(3); s.sendall(b"hi"); print(s.recv(64).decode())
`

const udpAnswerer = `
import socket,sys
h,p=sys.argv[1].rsplit(":",1)
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM); s.bind((h,int(p)))
while True:
    d,a=s.recvfrom(64); s.sendto(b"exit:"+d,a)
`

const udpAsker = `
import socket,sys
h,p=sys.argv[1].rsplit(":",1)
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM); s.settimeout(2); s.sendto(b"hi",(h,int(p))); print(s.recv(64).decode())
`

// ReachUDP is Reach for a tunnel that carries datagrams only.
func ReachUDP(t *testing.T, entryNS, dial, exitNS, door string) error {
	t.Helper()
	return reach(entryNS, dial, exitNS, door, udpAnswerer, udpAsker)
}

// Reach answers at door in the exit's namespace and waits until the entry gets that answer at dial.
func Reach(t *testing.T, entryNS, dial, exitNS, door string) error {
	t.Helper()
	return reach(entryNS, dial, exitNS, door, answerer, asker)
}

func reach(entryNS, dial, exitNS, door, answerer, asker string) error {
	server := exec.CommandContext(context.Background(), "ip", "netns", "exec", exitNS, "python3", "-c", answerer, door)
	if err := server.Start(); err != nil {
		return err
	}
	defer func() {
		_ = server.Process.Kill()
		_ = server.Wait()
	}()
	var out []byte
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		out, _ = exec.CommandContext(context.Background(), "ip", "netns", "exec", entryNS, "python3", "-c", asker, dial).CombinedOutput()
		if strings.TrimSpace(string(out)) == "exit:hi" {
			return nil
		}
	}
	return fmt.Errorf("no answer in 30 seconds: %s", out)
}
