package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
)

const bundlePassword = "enginetest"

var webPorts = []int{443, 8443, 2053, 2083, 2087, 2096}

type download struct{ url, sha256, file string }

// The releases the comparison was made with, for linux/amd64.
var downloads = map[string]download{
	"rathole": {
		"https://github.com/rathole-org/rathole/releases/download/v0.5.0/rathole-x86_64-unknown-linux-gnu.zip",
		"3e7d0d0f365120cd3cd351d147d1a12ee960c8068b464d4dd533a3821873b80e", "rathole",
	},
	"backhaul": {
		"https://github.com/power0matin/Backhaul/releases/download/v0.8.1/backhaul_linux_amd64.tar.gz",
		"3220e52757517b997992ac13f89c265b73ef9539962d06232d4d5e9c48716e78", "backhaul",
	},
}

// initKit makes the folder that goes to both servers: this program, the plan, a test certificate and the engines.
func initKit(ctx context.Context, p Plan) error {
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	p.Secret = hex.EncodeToString(secret)
	if err := p.validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(p.path("bin"), 0o700); err != nil {
		return err
	}
	if err := p.makeCertificate(ctx); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(p.path(planFile), append(b, '\n'), 0o600); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	program, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	if err := os.WriteFile(p.path("enginetest"), program, 0o755); err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	if err := backpack.Install(ctx, client, backpack.ReleaseBaseURL, backpack.PinnedVersion, "amd64", p.path("bin/backpack")); err != nil {
		return fmt.Errorf("backpack: %w", err)
	}
	for name, d := range downloads {
		if err := d.get(ctx, client, p.path("bin/"+name)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func (p Plan) makeCertificate(ctx context.Context) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	now := time.Now()
	t := &x509.Certificate{
		SerialNumber: big.NewInt(now.UnixNano()), Subject: pkix.Name{CommonName: p.Domain}, DNSNames: []string{p.Domain},
		NotBefore: now.Add(-24 * time.Hour), NotAfter: now.AddDate(0, 0, 60),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(p.path("cert.pem"), cert, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(p.path("key.pem"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, "openssl", "pkcs12", "-export", "-out", p.path("cert.pfx"), "-inkey", p.path("key.pem"),
		"-in", p.path("cert.pem"), "-passout", "pass:"+bundlePassword).CombinedOutput()
	if err != nil {
		return fmt.Errorf("openssl: %w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

func (d download) get(ctx context.Context, client *http.Client, to string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.url, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", d.url, res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 100<<20))
	if err != nil {
		return err
	}
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != d.sha256 {
		return errors.New("the download does not match its checksum")
	}
	program, err := unpack(b, d.file)
	if err != nil {
		return err
	}
	return os.WriteFile(to, program, 0o755)
}

func unpack(archive []byte, name string) ([]byte, error) {
	if z, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive))); err == nil {
		f, err := z.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(f)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if filepath.Base(h.Name) == name && h.Typeflag == tar.TypeReg {
			return io.ReadAll(tr)
		}
	}
}

// check opens every port the test needs for a moment and says which are taken.
func check(ctx context.Context, p Plan, side string, out io.Writer) bool {
	good := true
	say := func(what string, err error, must bool) {
		state := "free"
		if err != nil {
			state = "NOT FREE: " + err.Error()
			good = good && !must
		}
		fmt.Fprintf(out, "%-22s %s\n", what, state)
	}
	fmt.Fprintf(out, "server clock (UTC)     %s\n", time.Now().UTC().Format(time.RFC3339))
	tcp := func(addr string) error {
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
		if err == nil {
			err = ln.Close()
		}
		return err
	}
	say(fmt.Sprintf("TCP %d (test port)", p.Port), tcp(fmt.Sprintf("0.0.0.0:%d", p.Port)), true)
	for _, port := range []int{entryPort, exitPort} {
		say(fmt.Sprintf("TCP 127.0.0.1:%d", port), tcp(fmt.Sprintf("127.0.0.1:%d", port)), true)
	}
	for _, name := range []string{"tcp_congestion_control", "icmp_echo_ignore_all"} {
		b, _ := os.ReadFile("/proc/sys/net/ipv4/" + name)
		fmt.Fprintf(out, "%-22s %s\n", name, bytes.TrimSpace(b))
	}
	if side == sideAbroad {
		first, err := p.probePort()
		if err == nil {
			err = udpFree(ctx, fmt.Sprintf("%d-%d", first, first))
		}
		say(fmt.Sprintf("UDP %d (for probe)", first), err, true)
	}
	if side == sideIran {
		say(fmt.Sprintf("TCP %d", backPort), tcp(fmt.Sprintf("0.0.0.0:%d", backPort)), true)
		for _, port := range webPorts {
			if port != p.Port {
				say(fmt.Sprintf("TCP %d", port), tcp(fmt.Sprintf("0.0.0.0:%d", port)), false)
			}
		}
		say("UDP "+p.UDPPorts, udpFree(ctx, p.UDPPorts), true)
		cert, key := p.certificate()
		for _, file := range []string{cert, key} {
			f, err := os.Open(file)
			if err != nil {
				fmt.Fprintln(out, "certificate:", err)
				good = false
				continue
			}
			f.Close()
		}
	}
	ping, err := (&net.ListenConfig{}).ListenPacket(ctx, "ip4:icmp", "0.0.0.0")
	if err == nil {
		err = ping.Close()
	}
	say("ping (needs root)", err, true)
	return good
}

func udpFree(ctx context.Context, ports string) error {
	first, last, err := dalan.ParseUDPPorts(ports)
	if err != nil {
		return err
	}
	for port := first; port <= last; port++ {
		c, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp", fmt.Sprintf("0.0.0.0:%d", port))
		if err != nil {
			return err
		}
		c.Close()
	}
	return nil
}
