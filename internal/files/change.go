package files

import (
	"archive/zip"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
)

const (
	OpFolder  = "folder"
	OpRename  = "rename"
	OpMove    = "move"
	OpCopy    = "copy"
	OpDelete  = "delete"
	OpText    = "text"
	OpMode    = "mode"
	OpUnzip   = "unzip"
	OpRestore = "restore"
	OpPurge   = "purge"
	OpFetch   = "fetch"
	opPlace   = "place"
	opUnpack  = "unpack"

	maxUnzipFiles = 100_000
	// TrashFor is how long deleted things can be put back.
	TrashFor = 30 * 24 * time.Hour
)

// Op is one change to the files of a server.
type Op struct {
	// Kind is folder, rename, move, copy, delete, text, mode, unzip, restore, purge or fetch.
	Kind string `json:"kind" example:"rename"`
	// Paths are the entries changed; for restore and purge the ids in the trash.
	Paths []string `json:"paths" example:"/srv/files/old.txt"`
	// To is the folder something new is put in.
	To string `json:"to" example:"/srv/files"`
	// Name is the new name, of a folder made or an entry renamed.
	Name string `json:"name" example:"new.txt"`
	Text string `json:"text" example:""`
	// ModTime is the one the edited text was read with, 0 to save in any case.
	ModTime int64 `json:"modTime" example:"0"`
	// Mode is three octal digits.
	Mode string `json:"mode" example:"644"`
	// URL is the link a fetch downloads.
	URL string `json:"url" example:"https://example.com/file.zip"`
}

// FileMove is an entry that is somewhere else now; To is empty when it is gone.
type FileMove struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// FileResult is what a finished change left behind.
type FileResult struct {
	Made  []string   `json:"made"`
	Moved []FileMove `json:"moved"`
}

type progress func(done, total int64)

// Apply does one change. What the service's sandbox refuses is done again by the helper.
func (s *Store) Apply(ctx context.Context, op Op, report progress) (FileResult, error) {
	defer s.changed()
	if report == nil {
		report = func(int64, int64) {}
	}
	if op.Kind == OpFetch {
		return s.fetch(ctx, op, report)
	}
	if len(op.Paths) == 0 && op.Kind != OpFolder {
		return FileResult{}, ErrNotFound
	}
	if op.Kind == OpFolder || op.Kind == OpText || op.Kind == OpUnzip || op.Kind == OpRename {
		return s.step(ctx, op, report)
	}
	var all FileResult
	for _, p := range op.Paths {
		one := op
		one.Paths = []string{p}
		res, err := s.step(ctx, one, report)
		all.Made, all.Moved = append(all.Made, res.Made...), append(all.Moved, res.Moved...)
		if err != nil {
			return all, err
		}
	}
	return all, nil
}

func (s *Store) step(ctx context.Context, op Op, report progress) (FileResult, error) {
	if report == nil {
		report = func(int64, int64) {}
	}
	res, err := s.do(ctx, op, report)
	if s.helper != nil && (errors.Is(err, syscall.EROFS) || errors.Is(err, fs.ErrPermission)) {
		res, err = s.helper(op, s.UnlockedFor() > 0)
	}
	return res, plain(err)
}

func (s *Store) do(ctx context.Context, op Op, report progress) (FileResult, error) {
	first := ""
	if len(op.Paths) > 0 {
		first = op.Paths[0]
	}
	switch op.Kind {
	case OpRestore:
		return s.restore(ctx, first, report)
	case OpPurge:
		return FileResult{}, s.purge(first)
	case OpFolder:
		dir, err := s.target(op.To)
		if err != nil {
			return FileResult{}, err
		}
		return s.makeFolder(dir, op.Name)
	case opPlace, opUnpack:
		dir, err := s.target(op.To)
		if err != nil {
			return FileResult{}, err
		}
		if op.Kind == opUnpack {
			made, err := s.unzip(ctx, first, dir, op.Name, report)
			if err == nil {
				err = os.Remove(first)
			}
			return FileResult{Made: []string{made}}, err
		}
		p, err := s.put(ctx, first, dir, op.Name, true, report)
		return FileResult{Made: []string{p}}, err
	}
	p, err := parse(first)
	if err != nil {
		return FileResult{}, err
	}
	info, err := os.Lstat(p)
	if err != nil {
		return FileResult{}, err
	}
	switch op.Kind {
	case OpRename:
		if err := cmp.Or(s.mayChange(p), checkName(op.Name)); err != nil {
			return FileResult{}, err
		}
		return s.rename(p, op.Name)
	case OpMove, OpCopy:
		dir, err := s.target(op.To)
		if err != nil {
			return FileResult{}, err
		}
		move := op.Kind == OpMove
		if move {
			if err := s.mayChange(p); err != nil {
				return FileResult{}, err
			}
			if path.Dir(p) == dir {
				return FileResult{}, errors.New("it is already in this folder")
			}
		}
		if info.IsDir() && within(real(dir), real(p)) {
			return FileResult{}, errors.New("a folder can't be put inside itself")
		}
		if s.hidden(p) || inAny(real(p), kernelFolders) {
			return FileResult{}, ErrNotFound
		}
		made, err := s.put(ctx, p, dir, path.Base(p), move, report)
		res := FileResult{Made: []string{made}}
		if move && err == nil {
			res.Moved = []FileMove{{p, made}}
		}
		return res, err
	case OpDelete:
		if err := s.mayChange(p); err != nil {
			return FileResult{}, err
		}
		return FileResult{Moved: []FileMove{{From: p}}}, s.trash(ctx, p, info, report)
	case OpText:
		return FileResult{}, s.writeText(p, op.Text, op.ModTime)
	case OpMode:
		if err := cmp.Or(s.mayChange(p), s.mayChange(real(p))); err != nil {
			return FileResult{}, err
		}
		mode, err := strconv.ParseUint(op.Mode, 8, 32)
		if err != nil || len(op.Mode) != 3 {
			return FileResult{}, errors.New("permissions are three digits from 0 to 7")
		}
		return FileResult{}, os.Chmod(p, fs.FileMode(mode))
	case OpUnzip:
		dir := path.Dir(p)
		if err := s.mayFill(dir); err != nil {
			return FileResult{}, err
		}
		made, err := s.unzip(ctx, p, dir, strings.TrimSuffix(path.Base(p), path.Ext(p)), report)
		return FileResult{Made: []string{made}}, err
	}
	return FileResult{}, fmt.Errorf("%q is not a change", op.Kind)
}

// target checks a folder something new is put in.
func (s *Store) target(dir string) (string, error) {
	dir, err := parse(dir)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", errors.New("that folder is not there any more")
	}
	return dir, s.mayFill(dir)
}

func (s *Store) makeFolder(dir, name string) (FileResult, error) {
	if err := checkName(name); err != nil {
		return FileResult{}, err
	}
	p := path.Join(dir, name)
	if err := os.Mkdir(p, dirMode); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return FileResult{}, ErrNameTaken
		}
		return FileResult{}, err
	}
	// The service's umask would keep the folder from every other program.
	return FileResult{Made: []string{p}}, os.Chmod(p, dirMode)
}

func (s *Store) rename(p, name string) (FileResult, error) {
	s.naming.Lock()
	defer s.naming.Unlock()
	to := path.Join(path.Dir(p), name)
	if to == p {
		return FileResult{}, nil
	}
	if _, err := os.Lstat(to); err == nil {
		return FileResult{}, ErrNameTaken
	}
	return FileResult{Made: []string{to}, Moved: []FileMove{{p, to}}}, os.Rename(p, to)
}

// put brings an entry into dir under a free name, keeping what is there.
func (s *Store) put(ctx context.Context, from, dir, name string, move bool, report progress) (string, error) {
	if err := checkName(name); err != nil {
		return "", err
	}
	info, err := os.Lstat(from)
	if err != nil {
		return "", err
	}
	if move {
		s.naming.Lock()
		to := path.Join(dir, freeName(dir, name, info.IsDir()))
		err := os.Rename(from, to)
		s.naming.Unlock()
		if err == nil || !errors.Is(err, syscall.EXDEV) {
			return to, err
		}
	}
	// A copy grows under a name of its own, so nobody opens or shares half a file.
	if err := s.room(dir, s.size(from, info)); err != nil {
		return "", err
	}
	part := path.Join(dir, ".dalan-"+random.Seq(8)+".part")
	if err := s.copyTree(ctx, from, part, report); err != nil {
		_ = os.RemoveAll(part)
		return "", err
	}
	s.naming.Lock()
	to := path.Join(dir, freeName(dir, name, info.IsDir()))
	err = os.Rename(part, to)
	s.naming.Unlock()
	if err == nil && move {
		if err = os.RemoveAll(from); err != nil {
			// Still in its old place, so the copy goes: the helper starts over.
			_ = os.RemoveAll(to)
		}
	}
	return to, err
}

func (s *Store) size(p string, info fs.FileInfo) int64 {
	if info.IsDir() {
		return s.weigh(p)
	}
	return info.Size()
}

func (s *Store) copyTree(ctx context.Context, from, to string, report progress) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	total, done := s.size(from, info), int64(0)
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		p = filepath.ToSlash(p)
		if s.hidden(p) {
			return filepath.SkipDir
		}
		dest := path.Join(to, strings.TrimPrefix(p, from))
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			if err := os.Mkdir(dest, 0o700); err != nil {
				return err
			}
			return os.Chmod(dest, info.Mode().Perm()|0o700)
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(target, dest)
		case d.Type().IsRegular():
			return copyFile(ctx, p, dest, info, func(n int64) { done += n; report(done, total) })
		}
		return nil
	})
}

type countingReader struct {
	ctx  context.Context
	from io.Reader
	add  func(int64)
}

func (r countingReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.from.Read(b)
	r.add(int64(n))
	return n, err
}

func copyFile(ctx context.Context, from, to string, info fs.FileInfo, add func(int64)) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := writeNew(to, countingReader{ctx, in, add}, info.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}

func writeNew(to string, from io.Reader, mode fs.FileMode) error {
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.CopyBuffer(struct{ io.Writer }{out}, from, make([]byte, 256<<10))
	return cmp.Or(err, out.Chmod(mode), out.Close())
}

func (s *Store) writeText(p, text string, modTime int64) error {
	target := real(p)
	if err := cmp.Or(s.mayChange(p), s.mayChange(target)); err != nil {
		return err
	}
	if len(text) > MaxText {
		return errors.New("this text is too long for the editor")
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrNotFile
	}
	if modTime != 0 && info.ModTime().Unix() != modTime {
		return errors.New("this file was changed meanwhile; open it again")
	}
	// Written in place: a new file would lose the owner, which the service may not set back.
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	_, err = out.WriteString(text)
	return cmp.Or(err, out.Sync(), out.Close())
}

func (s *Store) unzip(ctx context.Context, p, dir, name string, report progress) (string, error) {
	r, err := zip.OpenReader(p)
	if err != nil {
		if errors.Is(err, zip.ErrFormat) {
			return "", errors.New("this is not a zip file, or it is damaged")
		}
		return "", err
	}
	defer r.Close()
	if len(r.File) > maxUnzipFiles {
		return "", errors.New("this zip holds too many files")
	}
	var total, done int64
	for _, f := range r.File {
		total += int64(min(f.UncompressedSize64, 1<<40))
	}
	if err := s.room(dir, total); err != nil {
		return "", err
	}
	if checkName(name) != nil {
		name = "unzipped"
	}
	part := path.Join(dir, ".dalan-"+random.Seq(8)+".part")
	if err := os.Mkdir(part, 0o700); err != nil {
		return "", err
	}
	defer os.RemoveAll(part)
	for _, f := range r.File {
		rel := path.Clean("/" + strings.ReplaceAll(f.Name, "\\", "/"))
		if rel == "/" || (!f.Mode().IsRegular() && !f.Mode().IsDir()) {
			continue
		}
		dest := path.Join(part, rel)
		if err := os.MkdirAll(path.Dir(dest), dirMode); err != nil {
			return "", err
		}
		if f.Mode().IsDir() {
			if err := os.MkdirAll(dest, dirMode); err != nil {
				return "", err
			}
			continue
		}
		in, err := f.Open()
		if err != nil {
			return "", err
		}
		// Sizes in a zip are only claims, so the copy stops just after the one the free space was checked
		// for; the byte more lets the reader reach the end and compare the checksum.
		body := countingReader{ctx, io.LimitReader(in, int64(f.UncompressedSize64)+1), func(n int64) { done += n; report(done, total) }}
		err = cmp.Or(writeNew(dest, body, fileMode), in.Close())
		if err != nil {
			return "", err
		}
	}
	if err := filepath.WalkDir(part, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			err = os.Chmod(p, dirMode)
		}
		return err
	}); err != nil {
		return "", err
	}
	s.naming.Lock()
	defer s.naming.Unlock()
	to := path.Join(dir, freeName(dir, name, true))
	return to, os.Rename(part, to)
}

// TrashedFile is something deleted that can still be put back.
type TrashedFile struct {
	Id   string `json:"id" example:"k3v9x2ab4c5d"`
	Name string `json:"name" example:"old-backup.zip"`
	// From is the folder it was deleted from.
	From string `json:"from" example:"/srv/files"`
	Dir  bool   `json:"dir" example:"false"`
	Size int64  `json:"size" example:"16882073"`
	// At is when it was deleted, Unix seconds.
	At int64 `json:"at" example:"1798700000"`
}

func (s *Store) trash(ctx context.Context, p string, info fs.FileInfo, report progress) error {
	t := TrashedFile{Id: random.Seq(12), Name: path.Base(p), From: path.Dir(p), Dir: info.IsDir(), Size: s.size(p, info), At: s.now().Unix()}
	box := s.state("trash", t.Id)
	if err := os.Mkdir(box, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(t)
	if err == nil {
		err = os.WriteFile(path.Join(box, "info.json"), raw, 0o600)
	}
	if err == nil {
		// The name may be one that no longer passes checkName, so the box keeps it as "item".
		_, err = s.put(ctx, p, box, "item", true, report)
	}
	if err != nil {
		if _, gone := os.Lstat(p); gone == nil {
			_ = os.RemoveAll(box)
		}
	}
	return err
}

func (s *Store) boxed(id string) (TrashedFile, error) {
	var t TrashedFile
	if checkName(id) != nil {
		return t, ErrNotFound
	}
	raw, err := os.ReadFile(s.state("trash", id, "info.json"))
	if err != nil {
		return t, err
	}
	return t, json.Unmarshal(raw, &t)
}

// Trash lists what can be put back, newest first.
func (s *Store) Trash() ([]TrashedFile, error) {
	boxes, err := os.ReadDir(s.state("trash"))
	if err != nil {
		return nil, plain(err)
	}
	out := []TrashedFile{}
	for _, box := range boxes {
		if t, err := s.boxed(box.Name()); err == nil {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b TrashedFile) int { return int(b.At - a.At) })
	return out, nil
}

func (s *Store) restore(ctx context.Context, id string, report progress) (FileResult, error) {
	t, err := s.boxed(id)
	if err != nil {
		return FileResult{}, err
	}
	dir := t.From
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		// Its folder may be gone too; My files is always there.
		dir = s.opt.Home
	}
	if dir, err = s.target(dir); err != nil {
		return FileResult{}, err
	}
	made, err := s.put(ctx, s.state("trash", id, "item"), dir, t.Name, true, report)
	if err != nil {
		return FileResult{}, err
	}
	return FileResult{Made: []string{made}}, os.RemoveAll(s.state("trash", id))
}

func (s *Store) purge(id string) error {
	if checkName(id) != nil {
		return ErrNotFound
	}
	return os.RemoveAll(s.state("trash", id))
}

// Clean empties what is too old: the trash after TrashFor, uploads nobody finished after a week.
func (s *Store) Clean() {
	defer s.changed()
	boxes, _ := os.ReadDir(s.state("trash"))
	for _, box := range boxes {
		t, err := s.boxed(box.Name())
		if err != nil || s.now().Sub(time.Unix(t.At, 0)) < TrashFor {
			continue
		}
		if _, err := s.step(context.Background(), Op{Kind: OpPurge, Paths: []string{box.Name()}}, nil); err != nil {
			logger.Warning("files: emptying the trash:", err)
		}
	}
	for dir, age := range map[string]time.Duration{"uploads": uploadFor, "thumbs": TrashFor} {
		list, _ := os.ReadDir(s.state(dir))
		for _, f := range list {
			if info, err := f.Info(); err == nil && s.now().Sub(info.ModTime()) > age {
				_ = os.RemoveAll(s.state(dir, f.Name()))
			}
		}
	}
}
