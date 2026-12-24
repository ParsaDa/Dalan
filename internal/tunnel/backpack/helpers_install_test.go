package backpack

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func pinXray(t *testing.T, sum string) {
	t.Helper()
	saved := helperPins[helperXray]
	t.Cleanup(func() { helperPins[helperXray] = saved })
	pin := saved
	pin.assets = map[string]helperAsset{runtime.GOARCH: {name: "Xray.zip", sum: sum}}
	helperPins[helperXray] = pin
}

func TestATunnelThatNeedsAHelperWaitsForItsDownloadAndRefusesAnotherBuild(t *testing.T) {
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	w, _ := zw.Create("xray")
	_, _ = w.Write([]byte("PROGRAM"))
	zw.Close()
	sum := sha256.Sum256(archive.Bytes())
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		_, _ = w.Write(archive.Bytes())
	}))
	defer srv.Close()
	vision := model.ServerTunnel{Transport: methodVision, Role: model.TunnelRolePortal}
	installer := func() (*Helpers, chan struct{}) {
		ready := make(chan struct{}, 1)
		return &Helpers{
			Root: t.TempDir(), BaseURL: srv.URL, ArchiveDirs: []string{t.TempDir()},
			Client: srv.Client, Ready: func() { ready <- struct{}{} },
		}, ready
	}

	pinXray(t, hex.EncodeToString(sum[:]))
	h, ready := installer()
	if err := h.Ensure(vision); err == nil || !strings.Contains(err.Error(), "downloading xray") {
		t.Fatalf("Ensure while downloading = %v, want it to say so", err)
	}
	close(release)
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("Ready was not called after the install")
	}
	if err := h.Ensure(vision); err != nil {
		t.Fatalf("Ensure after the install = %v", err)
	}
	if got, _ := os.ReadFile(helperPath(h.Root, helperXray, runtime.GOARCH)); string(got) != "PROGRAM" {
		t.Fatalf("installed %q", got)
	}

	pinXray(t, strings.Repeat("0", 64))
	h, _ = installer()
	if err := h.Install(t.Context(), helperXray, runtime.GOARCH); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("Install of another build = %v, want it refused", err)
	}
	if _, err := os.Stat(helperPath(h.Root, helperXray, runtime.GOARCH)); err == nil {
		t.Fatal("a build with the wrong checksum was put in place")
	}
}
