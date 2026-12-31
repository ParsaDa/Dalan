package files

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shirou/gopsutil/v4/disk"
)

const (
	maxEntries = 5000
	maxFound   = 500
	maxWalk    = 300_000
	countUpTo  = 1000
	MaxText    = 1 << 20
	spaceFor   = 30 * time.Second
)

const (
	KindVideo     = "video"
	KindPhotos    = "photos"
	KindApps      = "apps"
	KindArchives  = "archives"
	KindDocuments = "documents"
	KindSystem    = "system"
)

var kindOrder = []string{KindVideo, KindPhotos, KindApps, KindArchives, KindDocuments}

var kindOfExt = map[string]string{}

func init() {
	for kind, list := range map[string]string{
		KindVideo:    "mp4 mkv mov avi webm m4v ts mpg mpeg wmv flv 3gp",
		KindPhotos:   "png jpg jpeg gif webp svg avif heic bmp tif tiff ico",
		KindApps:     "apk exe dmg ipa msi deb rpm appimage pkg aab xapk apks",
		KindArchives: "zip gz tgz tar xz bz2 7z rar zst iso img bin db sql dat",
	} {
		for ext := range strings.FieldsSeq(list) {
			kindOfExt[ext] = kind
		}
	}
}

var textExt = strings.Fields("txt md log conf cfg ini json yaml yml toml xml csv sh bash py js ts css html htm env service list rules sql go php pem crt pub srt vtt")

func itoa(i int) string { return strconv.Itoa(i) }

func ext(name string) string { return strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".") }

func KindOf(name string) string {
	if kind, ok := kindOfExt[ext(name)]; ok {
		return kind
	}
	return KindDocuments
}

// FileEntry is one file or folder of a server.
type FileEntry struct {
	Name string `json:"name" example:"client-guide.pdf"`
	Path string `json:"path" example:"/srv/files/client-guide.pdf"`
	Dir  bool   `json:"dir" example:"false"`
	Size int64  `json:"size" example:"2516582"`
	// ModTime is Unix seconds.
	ModTime int64 `json:"modTime" example:"1798700000"`
	// Mode is the three octal digits of owner, group and everyone.
	Mode string `json:"mode" example:"644"`
	Kind string `json:"kind" example:"documents"`
	// Count is how many entries a folder holds, at most 1000.
	Count int `json:"count" example:"0"`
	// Link tells that this only points to another place.
	Link bool `json:"link" example:"false"`
	// Locked folders and files need the panel password before a change.
	Locked bool `json:"locked" example:"false"`
	// Private things hold passwords or keys and can't be shared.
	Private bool `json:"private" example:"false"`
	// Text files are small enough to open in the editor.
	Text bool `json:"text" example:"false"`
}

// FileListing is one folder of a server.
type FileListing struct {
	Path string `json:"path" example:"/srv/files"`
	Home string `json:"home" example:"/srv/files"`
	// Locked tells that nothing can be put in this folder now.
	Locked bool `json:"locked" example:"false"`
	// Fixed folders stay closed also after the unlock: they are the panel's or the kernel's.
	Fixed bool `json:"fixed" example:"false"`
	// UnlockedFor is how many more seconds the system folders can be changed.
	UnlockedFor int         `json:"unlockedFor" example:"0"`
	Entries     []FileEntry `json:"entries"`
	// More tells that the folder holds more than the entries listed.
	More bool `json:"more" example:"false"`
}

func (s *Store) entry(dir string, info fs.FileInfo) FileEntry {
	p := path.Join(dir, info.Name())
	e := FileEntry{Name: info.Name(), Path: p, Link: info.Mode()&fs.ModeSymlink != 0}
	if e.Link {
		if target, err := os.Stat(p); err == nil {
			info = target
		}
	}
	e.Dir, e.ModTime = info.IsDir(), info.ModTime().Unix()
	e.Mode = strconv.FormatUint(uint64(info.Mode().Perm())|0o1000, 8)[1:]
	e.Private = s.MayShare(p) != nil
	if e.Dir {
		e.Locked = s.mayFill(p) != nil
		if f, err := os.Open(p); err == nil {
			names, _ := f.Readdirnames(countUpTo)
			_ = f.Close()
			e.Count = len(names)
			if p == s.opt.Home {
				e.Count--
			}
		}
		return e
	}
	e.Locked = s.mayFill(dir) != nil
	e.Size, e.Kind = info.Size(), KindOf(e.Name)
	e.Text = info.Mode().IsRegular() && e.Size <= MaxText && (ext(e.Name) == "" || slices.Contains(textExt, ext(e.Name)))
	return e
}

func (s *Store) List(dir string) (FileListing, error) {
	dir, err := parse(dir)
	if err != nil {
		return FileListing{}, err
	}
	if s.hidden(dir) {
		return FileListing{}, ErrNotFound
	}
	fill := s.mayFill(dir)
	out := FileListing{Path: dir, Home: s.opt.Home, Locked: fill != nil, Fixed: errors.Is(fill, ErrPanelOwn), UnlockedFor: int(s.UnlockedFor().Seconds()), Entries: []FileEntry{}}
	f, err := os.Open(dir)
	if err != nil {
		return FileListing{}, plain(err)
	}
	defer f.Close()
	names, err := f.Readdirnames(maxEntries + 2)
	if err != nil && !errors.Is(err, io.EOF) {
		return FileListing{}, plain(err)
	}
	slices.Sort(names)
	for _, name := range names {
		if s.hidden(path.Join(dir, name)) {
			continue
		}
		if len(out.Entries) == maxEntries {
			out.More = true
			break
		}
		if info, err := os.Lstat(path.Join(dir, name)); err == nil {
			out.Entries = append(out.Entries, s.entry(dir, info))
		}
	}
	return out, nil
}

// Stat describes one entry; for a share it is refused when it holds secrets.
func (s *Store) Stat(p string, share bool) (FileEntry, error) {
	p, err := parse(p)
	if err != nil {
		return FileEntry{}, err
	}
	if share {
		if err := s.MayShare(p); err != nil {
			return FileEntry{}, err
		}
	}
	info, err := os.Lstat(p)
	if err != nil || s.hidden(p) {
		return FileEntry{}, ErrNotFound
	}
	e := s.entry(path.Dir(p), info)
	if e.Dir {
		e.Size = s.weigh(p)
	}
	return e, nil
}

func (s *Store) weigh(dir string) (sum int64) {
	_ = s.walk(dir, func(_ string, info fs.FileInfo) error { sum += info.Size(); return nil })
	return sum
}

// walk visits the ordinary files under dir, leaving out links and the store's own folder.
func (s *Store) walk(dir string, visit func(p string, info fs.FileInfo) error) error {
	seen := 0
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		p = filepath.ToSlash(p)
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if s.hidden(p) || inAny(p, kernelFolders) {
				return filepath.SkipDir
			}
			return nil
		}
		if seen++; seen > maxWalk {
			return filepath.SkipAll
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		return visit(p, info)
	})
}

// Find returns the files of one kind in My files, newest first.
func (s *Store) Find(kind string) ([]FileEntry, error) {
	found := []FileEntry{}
	err := s.walk(s.opt.Home, func(p string, info fs.FileInfo) error {
		if KindOf(info.Name()) == kind {
			found = append(found, s.entry(path.Dir(p), info))
		}
		return nil
	})
	slices.SortFunc(found, func(a, b FileEntry) int { return int(b.ModTime - a.ModTime) })
	return found[:min(len(found), maxFound)], err
}

// FileSpaceKind is the room one kind of file takes.
type FileSpaceKind struct {
	Kind  string `json:"kind" example:"video"`
	Bytes int64  `json:"bytes" example:"4939212390"`
}

// FileSpace is the disk of a server and what My files put on it.
type FileSpace struct {
	Total int64           `json:"total" example:"26843545600"`
	Free  int64           `json:"free" example:"12025908428"`
	Kinds []FileSpaceKind `json:"kinds"`
}

func (s *Store) Space() (FileSpace, error) {
	s.mu.Lock()
	if s.space != nil && s.now().Sub(s.spaceAt) < spaceFor {
		defer s.mu.Unlock()
		return *s.space, nil
	}
	s.mu.Unlock()
	usage, err := disk.Usage(filepath.FromSlash(s.opt.Home))
	if err != nil {
		return FileSpace{}, err
	}
	sums := map[string]int64{}
	if err := s.walk(s.opt.Home, func(_ string, info fs.FileInfo) error {
		sums[KindOf(info.Name())] += info.Size()
		return nil
	}); err != nil {
		return FileSpace{}, err
	}
	out := FileSpace{Total: int64(usage.Total), Free: int64(usage.Free), Kinds: []FileSpaceKind{}}
	rest := int64(usage.Total) - int64(usage.Free)
	for _, kind := range kindOrder {
		if sums[kind] > 0 {
			out.Kinds = append(out.Kinds, FileSpaceKind{kind, sums[kind]})
			rest -= sums[kind]
		}
	}
	out.Kinds = append(out.Kinds, FileSpaceKind{KindSystem, max(0, rest)})
	s.mu.Lock()
	s.space, s.spaceAt = &out, s.now()
	s.mu.Unlock()
	return out, nil
}

func (s *Store) changed() {
	s.mu.Lock()
	s.space = nil
	s.mu.Unlock()
}

// room refuses work that would fill the disk to the brim, which stops Xray and the panel too.
func (s *Store) room(dir string, need int64) error {
	usage, err := disk.Usage(filepath.FromSlash(real(dir)))
	if err != nil {
		return nil
	}
	if int64(usage.Free)-need < 200<<20 {
		return errors.New("there is not enough free space on this server")
	}
	return nil
}

// FileText is the content of a small text file.
type FileText struct {
	Text string `json:"text" example:"hello"`
	// ModTime goes back with the save, so a change made meanwhile is not lost.
	ModTime int64 `json:"modTime" example:"1798700000"`
	Locked  bool  `json:"locked" example:"false"`
}

func (s *Store) ReadText(p string) (FileText, error) {
	f, info, err := s.Open(p, false)
	if err != nil {
		return FileText{}, err
	}
	defer f.Close()
	if info.Size() > MaxText {
		return FileText{}, errors.New("this file is too big for the editor; download it instead")
	}
	raw, err := io.ReadAll(io.LimitReader(f, MaxText+1))
	if err != nil {
		return FileText{}, plain(err)
	}
	if !utf8.Valid(raw) || slices.Contains(raw, 0) {
		return FileText{}, errors.New("this is not a text file")
	}
	return FileText{Text: string(raw), ModTime: info.ModTime().Unix(), Locked: s.mayChange(clean(p)) != nil}, nil
}

// Open returns an ordinary file for reading. Pipes and devices would block or never end.
func (s *Store) Open(p string, share bool) (*os.File, fs.FileInfo, error) {
	p, err := parse(p)
	if err != nil {
		return nil, nil, err
	}
	if share {
		if err := s.MayShare(p); err != nil {
			return nil, nil, err
		}
	}
	target := real(p)
	if s.hidden(target) || inAny(target, kernelFolders) {
		return nil, nil, ErrNotFound
	}
	info, err := os.Lstat(target)
	if err != nil {
		return nil, nil, plain(err)
	}
	if !info.Mode().IsRegular() {
		return nil, nil, ErrNotFile
	}
	f, err := os.Open(target)
	if err != nil {
		return nil, nil, plain(err)
	}
	return f, info, nil
}

// plain turns an error of the system into words without its inner paths.
func plain(err error) error {
	var pe *fs.PathError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return ErrNotFound
	case errors.Is(err, context.Canceled):
		return errors.New("canceled")
	case errors.As(err, &pe):
		return errors.New(path.Base(filepath.ToSlash(pe.Path)) + ": " + pe.Err.Error())
	}
	return err
}
