// Package files is the file manager of one server: what may be read, changed and shared,
// and the work itself. It knows nothing about the panel, nodes or HTTP routes.
package files

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	stateDir = ".dalan"
	// UnlockFor is how long system folders stay open after the panel password.
	UnlockFor = 15 * time.Minute
	fileMode  = 0o644
	dirMode   = 0o755
)

var (
	ErrLocked    = errors.New("system folders are view only; unlock changes first")
	ErrNotFound  = errors.New("there is no such file or folder")
	ErrSecret    = errors.New("this holds passwords or keys of the server, so it can't be shared")
	ErrPanelOwn  = errors.New("the panel keeps its own data here, so it can't be changed from Files")
	ErrNeeded    = errors.New("the server needs this folder where it is")
	ErrBadName   = errors.New("this name can't be used")
	ErrNameTaken = errors.New("that name is already used here")
	ErrNotFile   = errors.New("only ordinary files can be opened")
)

// Folders of the system: changing them can stop the server, so they open only for a while.
var systemFolders = []string{"/etc", "/usr", "/root", "/home", "/boot", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32"}

// Folders the kernel makes up; there is nothing in them to change or to download.
var kernelFolders = []string{"/proc", "/sys", "/dev", "/run"}

// Options say where the files of a server are and what belongs to the panel.
type Options struct {
	// Home is the folder behind "My files".
	Home string `json:"home"`
	// PanelData holds the panel's database and keys: never changed, never shared.
	PanelData []string `json:"panelData"`
	// Secrets may be changed like their surroundings but never shared.
	Secrets []string `json:"secrets"`
}

type Store struct {
	opt    Options
	naming sync.Mutex

	mu            sync.Mutex
	unlockedUntil time.Time
	space         *FileSpace
	spaceAt       time.Time

	thumbs chan struct{}
	run    *runner
	// helper does an op outside the service's sandbox; nil where there is none.
	helper func(op Op, unlocked bool) (FileResult, error)
	now    func() time.Time
}

func New(opt Options) (*Store, error) {
	opt.Home = clean(opt.Home)
	s := &Store{opt: opt, thumbs: make(chan struct{}, 2), run: newRunner(), helper: systemdHelper(opt), now: time.Now}
	if err := os.MkdirAll(opt.Home, dirMode); err != nil {
		return nil, err
	}
	for _, dir := range []string{"trash", "uploads", "thumbs"} {
		if err := os.MkdirAll(s.state(dir), 0o700); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) Home() string { return s.opt.Home }

func (s *Store) state(parts ...string) string {
	return path.Join(append([]string{s.opt.Home, stateDir}, parts...)...)
}

func clean(p string) string { return path.Clean("/" + strings.TrimPrefix(filepath.ToSlash(p), "/")) }

func init() {
	if filepath.Separator == '\\' {
		systemFolders = []string{"/Windows", "/Program Files", "/Program Files (x86)", "/ProgramData", "/Users"}
		kernelFolders = nil
	}
}

func within(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

func inAny(p string, dirs []string) bool {
	for _, d := range dirs {
		if within(p, d) {
			return true
		}
	}
	return false
}

// parse accepts an absolute path as the browser sent it.
func parse(p string) (string, error) {
	if p == "" || strings.ContainsRune(p, 0) || !strings.HasPrefix(filepath.ToSlash(p), "/") {
		return "", ErrNotFound
	}
	return clean(p), nil
}

// real resolves the links on the way to p, of which the last parts may not exist yet.
func real(p string) string {
	rest := ""
	for at := p; ; at = path.Dir(at) {
		if r, err := filepath.EvalSymlinks(at); err == nil {
			return clean(path.Join(filepath.ToSlash(r), rest))
		}
		if at == "/" {
			return p
		}
		rest = path.Join(path.Base(at), rest)
	}
}

func (s *Store) hidden(p string) bool { return within(p, s.state()) }

func (s *Store) panelOwn(p string) bool {
	return inAny(p, s.opt.PanelData) && !within(p, s.opt.Home)
}

// isSystem tells that changing the content of this folder needs the unlock.
func (s *Store) isSystem(dir string) bool {
	return dir == "/" || (inAny(dir, systemFolders) && !within(dir, s.opt.Home)) || inAny(dir, kernelFolders)
}

// UnlockedFor returns how long the system folders stay open, 0 when locked.
func (s *Store) UnlockedFor() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return max(0, s.unlockedUntil.Sub(s.now()))
}

func (s *Store) Unlock() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unlockedUntil = s.now().Add(UnlockFor)
}

func (s *Store) Lock() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unlockedUntil = time.Time{}
}

// mayFill tells whether something can be put in or taken out of a folder.
func (s *Store) mayFill(dir string) error {
	for _, d := range []string{dir, real(dir)} {
		switch {
		case s.hidden(d):
			return ErrNotFound
		case s.panelOwn(d), inAny(d, kernelFolders):
			return ErrPanelOwn
		case s.isSystem(d) && s.UnlockedFor() == 0:
			return ErrLocked
		}
	}
	return nil
}

// mayChange tells whether an entry itself can be moved, renamed, deleted or rewritten.
func (s *Store) mayChange(p string) error {
	if p == "/" {
		return ErrNeeded
	}
	resolved := path.Join(real(path.Dir(p)), path.Base(p))
	for _, q := range []string{p, resolved} {
		if s.hidden(q) {
			return ErrNotFound
		}
		if s.panelOwn(q) {
			return ErrPanelOwn
		}
		for _, keep := range append([]string{s.opt.Home}, append(append(append([]string{}, s.opt.PanelData...), systemFolders...), kernelFolders...)...) {
			if within(keep, q) {
				return ErrNeeded
			}
		}
	}
	return s.mayFill(path.Dir(p))
}

var secretFiles = []string{"/etc/shadow", "/etc/gshadow", "/etc/shadow-", "/etc/gshadow-", "/etc/ssh", "/etc/letsencrypt", "/etc/ssl/private", "/root/cert", "/root/.acme.sh"}

func (s *Store) secret(p string) bool {
	if s.panelOwn(p) || s.hidden(p) || inAny(p, kernelFolders) || inAny(p, secretFiles) || inAny(p, s.opt.Secrets) {
		return true
	}
	return strings.Contains(p+"/", "/.ssh/")
}

// MayShare refuses what holds passwords or keys, also when a link leads there or a folder contains it.
func (s *Store) MayShare(p string) error {
	p, err := parse(p)
	if err != nil {
		return err
	}
	for _, q := range []string{p, real(p)} {
		if s.secret(q) {
			return ErrSecret
		}
		for _, list := range [][]string{s.opt.PanelData, s.opt.Secrets, secretFiles, kernelFolders} {
			for _, keep := range list {
				if within(keep, q) && !within(q, s.opt.Home) {
					return ErrSecret
				}
			}
		}
	}
	return nil
}

func checkName(name string) error {
	if name == "" || name == "." || name == ".." || name == stateDir || len(name) > 255 ||
		strings.ContainsAny(name, "/\\\x00") || !utf8.ValidString(name) || strings.TrimSpace(name) != name {
		return ErrBadName
	}
	return nil
}

// freeName returns name, or "name (2).ext" and so on when it is taken in dir.
func freeName(dir, name string, isDir bool) string {
	stem, ext := name, ""
	if dot := strings.LastIndex(name, "."); dot > 0 && !isDir {
		stem, ext = name[:dot], name[dot:]
		if strings.HasSuffix(strings.ToLower(stem), ".tar") {
			stem, ext = stem[:len(stem)-4], stem[len(stem)-4:]+ext
		}
	}
	for i, try := 2, name; ; i++ {
		if _, err := os.Lstat(path.Join(dir, try)); errors.Is(err, os.ErrNotExist) {
			return try
		}
		try = stem + " (" + itoa(i) + ")" + ext
	}
}
