package backpack

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/ulikunitz/xz"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/engine"
)

const (
	helperXray    = "xray"
	helperSingBox = "sing-box"
	helperNaive   = "naive"

	helperRetryGap = 5 * time.Minute
	helperTimeout  = 10 * time.Minute
)

type helperAsset struct{ name, sum, dir string }

type helperPin struct {
	repo, version string
	members       []string // the program first, then the files it loads
	assets        map[string]helperAsset
}

// helperPins are the exact builds PinnedVersion of the engine works with, as the engine itself pins them.
var helperPins = map[string]helperPin{
	helperXray: {
		repo: "XTLS/Xray-core", version: "v26.3.27", members: []string{"xray"},
		assets: map[string]helperAsset{
			"amd64": {name: "Xray-linux-64.zip", sum: "23cd9af937744d97776ee35ecad4972cf4b2109d1e0fe6be9930467608f7c8ae"},
			"arm64": {name: "Xray-linux-arm64-v8a.zip", sum: "4d30283ae614e3057f730f67cd088a42be6fdf91f8639d82cb69e48cde80413c"},
		},
	},
	helperNaive: {
		repo: "klzgrad/naiveproxy", version: "v154.0.8037.49-5", members: []string{"naive"},
		assets: map[string]helperAsset{
			"amd64": {
				name: "naiveproxy-v154.0.8037.49-5-linux-x64.tar.xz", dir: "naiveproxy-v154.0.8037.49-5-linux-x64",
				sum: "80214dfea1767f6ecf63a3a79dc9f48b203460f51abc609357fff48dd5844c7d",
			},
			"arm64": {
				name: "naiveproxy-v154.0.8037.49-5-linux-arm64.tar.xz", dir: "naiveproxy-v154.0.8037.49-5-linux-arm64",
				sum: "8f4d917fa39a5d8cf1c17fc12ffd99ba84c015b62b43461d09cc074ca4114d8d",
			},
		},
	},
	helperSingBox: {
		repo: "SagerNet/sing-box", version: "v1.14.2", members: []string{"sing-box", "libcronet.so"},
		assets: map[string]helperAsset{
			"amd64": {
				name: "sing-box-1.14.2-linux-amd64.tar.gz", dir: "sing-box-1.14.2-linux-amd64",
				sum: "a684484d7477d1437282ee411f4d131d0340aaad60a7868841ebd5d87dd8a0c6",
			},
			"arm64": {
				name: "sing-box-1.14.2-linux-arm64.tar.gz", dir: "sing-box-1.14.2-linux-arm64",
				sum: "b43a1fb1bda131c6653576741ce527eb2bdeab7c9308ca90ee8b972abb7e4a7f",
			},
		},
	},
}

// Helpers installs the programs behind the HTTPS methods the first time a tunnel needs one.
type Helpers struct {
	Root    string
	BaseURL string
	// ArchiveDirs are searched before GitHub, for a server that cannot reach it.
	ArchiveDirs []string
	Client      func() *http.Client
	// Ready is called after an install, so the waiting tunnels can start.
	Ready func()

	mu    sync.Mutex
	state map[string]*helperState
}

type helperState struct {
	running bool
	err     error
	last    time.Time
}

// HelperRoot is where the engine looks for its helpers; it does not run a program from anywhere else.
const HelperRoot = "/usr/local/lib/backpack/helpers"

// HelperInstaller is the one installer of this server.
var HelperInstaller = &Helpers{
	Root: HelperRoot, BaseURL: ReleaseBaseURL, ArchiveDirs: []string{"/root", "/root/BackPack"},
	Client: func() *http.Client { return &http.Client{Timeout: helperTimeout} },
}

func helperPath(root, tool, arch string) string {
	return filepath.Join(root, tool, helperPins[tool].version+"-"+arch, tool)
}

func helperTool(t model.ServerTunnel) string {
	switch {
	case t.Mode == model.TunnelModeDirect:
		return ""
	case t.Transport == methodVision, t.Transport == methodXHTTP:
		return helperXray
	case t.Transport == methodNative && t.Role == model.TunnelRolePortal:
		return helperSingBox
	case t.Transport == methodNative:
		return helperNaive
	}
	return ""
}

// ErrHelperDownloading marks the time between the first need of a helper and its arrival.
var ErrHelperDownloading = errors.New("downloading")

// Ensure returns nil once the helper of t is installed. Until then it says what it is waiting for, while the
// download runs in the background.
func (h *Helpers) Ensure(t model.ServerTunnel) error {
	tool := helperTool(t)
	if tool == "" {
		return nil
	}
	if info, err := os.Stat(helperPath(h.Root, tool, runtime.GOARCH)); err == nil && info.Mode()&0o111 != 0 {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state == nil {
		h.state = map[string]*helperState{}
	}
	st := h.state[tool]
	if st == nil {
		st = &helperState{}
		h.state[tool] = st
	}
	switch {
	case st.running:
	case st.err != nil && time.Since(st.last) < helperRetryGap:
		return st.err
	default:
		st.running = true
		go h.run(tool, st)
	}
	return fmt.Errorf("%w %s, which the %s method runs through; the tunnel starts when it is here", ErrHelperDownloading, tool, t.Transport)
}

func (h *Helpers) run(tool string, st *helperState) {
	ctx, cancel := context.WithTimeout(context.Background(), helperTimeout)
	defer cancel()
	err := h.Install(ctx, tool, runtime.GOARCH)
	h.mu.Lock()
	st.running, st.err, st.last = false, err, time.Now()
	h.mu.Unlock()
	if err != nil {
		logger.Warning("BackPack helper:", err)
		return
	}
	if h.Ready != nil {
		h.Ready()
	}
}

// Install puts the pinned build of tool in place after checking its SHA-256.
func (h *Helpers) Install(ctx context.Context, tool, arch string) error {
	pin := helperPins[tool]
	asset, ok := pin.assets[arch]
	if !ok {
		return fmt.Errorf("%s is published for amd64 and arm64 only", tool)
	}
	url := fmt.Sprintf("%s/%s/releases/download/%s/%s", h.BaseURL, pin.repo, pin.version, asset.name)
	archive, err := h.archive(ctx, url, asset)
	if err != nil {
		return fmt.Errorf("could not get %s (%w); put the file from %s into %s and turn the tunnel off and on", tool, err, url, h.ArchiveDirs[0])
	}
	files, err := unpackHelper(asset, pin.members, archive)
	if err != nil {
		return fmt.Errorf("%s: %w", asset.name, err)
	}
	dir := filepath.Dir(helperPath(h.Root, tool, arch))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// The program goes last: its presence is what says the helper is complete.
	for _, name := range slices.Backward(pin.members) {
		mode := os.FileMode(0o644)
		if name == pin.members[0] {
			mode = 0o755
		}
		dest := filepath.Join(dir, name)
		if err := os.WriteFile(dest+".new", files[name], mode); err != nil {
			return err
		}
		if err := os.Rename(dest+".new", dest); err != nil {
			return err
		}
	}
	return nil
}

func (h *Helpers) archive(ctx context.Context, url string, asset helperAsset) ([]byte, error) {
	matches := func(raw []byte) bool {
		sum := sha256.Sum256(raw)
		return hex.EncodeToString(sum[:]) == asset.sum
	}
	for _, dir := range h.ArchiveDirs {
		if raw, err := os.ReadFile(filepath.Join(dir, asset.name)); err == nil && matches(raw) {
			return raw, nil
		}
	}
	raw, err := engine.Download(ctx, h.Client(), url)
	if err != nil {
		return nil, err
	}
	if !matches(raw) {
		return nil, errors.New("checksum mismatch")
	}
	return raw, nil
}

func unpackHelper(asset helperAsset, members []string, archive []byte) (map[string][]byte, error) {
	files := map[string][]byte{}
	take := func(name string, r io.Reader) error {
		for _, member := range members {
			if name != path.Join(asset.dir, member) {
				continue
			}
			raw, err := io.ReadAll(io.LimitReader(r, maxArchiveSize))
			if err != nil {
				return err
			}
			files[member] = raw
		}
		return nil
	}
	if path.Ext(asset.name) == ".zip" {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			r, err := f.Open()
			if err != nil {
				return nil, err
			}
			err = take(f.Name, r)
			r.Close()
			if err != nil {
				return nil, err
			}
		}
	} else if err := untar(asset.name, archive, take); err != nil {
		return nil, err
	}
	for _, member := range members {
		if len(files[member]) == 0 {
			return nil, fmt.Errorf("the archive holds no %s", member)
		}
	}
	return files, nil
}

func untar(name string, archive []byte, take func(string, io.Reader) error) error {
	var r io.Reader
	var err error
	if path.Ext(name) == ".xz" {
		r, err = xz.NewReader(bytes.NewReader(archive))
	} else {
		r, err = gzip.NewReader(bytes.NewReader(archive))
	}
	if err != nil {
		return err
	}
	tr := tar.NewReader(r)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		if err := take(header.Name, tr); err != nil {
			return err
		}
	}
}
