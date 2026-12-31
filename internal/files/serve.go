package files

import (
	"archive/zip"
	"context"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"
)

// stall is how long a download may stand still before its connection is closed.
const stall = 2 * time.Minute

func dispositionName(header string) string {
	_, params, err := mime.ParseMediaType(header)
	if err != nil {
		return ""
	}
	return path.Base(strings.ReplaceAll(params["filename"], "\\", "/"))
}

// Patient lets a transfer outlive the server's fixed limits for as long as bytes keep moving.
func Patient(w http.ResponseWriter) http.ResponseWriter {
	p := &patientWriter{ResponseWriter: w, deadlines: http.NewResponseController(w)}
	_ = p.deadlines.SetReadDeadline(time.Time{})
	p.extend()
	return p
}

type patientWriter struct {
	http.ResponseWriter
	deadlines *http.ResponseController
	extended  time.Time
}

func (p *patientWriter) extend() {
	if now := time.Now(); now.Sub(p.extended) > 5*time.Second {
		p.extended = now
		_ = p.deadlines.SetWriteDeadline(now.Add(stall))
	}
}

func (p *patientWriter) Write(b []byte) (int, error) {
	p.extend()
	return p.ResponseWriter.Write(b)
}

func (p *patientWriter) Unwrap() http.ResponseWriter { return p.ResponseWriter }

// Attachment makes a browser save the answer: a page or script among the files must never run here.
func Attachment(h http.Header, name string) {
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Cache-Control", "private, no-store")
}

// ZipName is the name several entries, or one folder, are downloaded under.
func ZipName(paths []string) string {
	if len(paths) == 1 && clean(paths[0]) != "/" {
		return path.Base(paths[0]) + ".zip"
	}
	return "files.zip"
}

// Take is what one download asks for.
type Take struct {
	Paths []string
	// Share is set for guests, who never get what holds secrets.
	Share bool
	// Flat leaves the folder's own name out of its zip.
	Flat bool
}

// Send answers a download: one file as it is and resumable, anything else as a zip.
func (s *Store) Send(w http.ResponseWriter, r *http.Request, take Take) error {
	paths, share := take.Paths, take.Share
	for _, p := range paths {
		if _, err := s.info(p, share); err != nil {
			return err
		}
	}
	if len(paths) == 0 {
		return ErrNotFound
	}
	if len(paths) == 1 {
		if info, err := s.info(paths[0], share); err == nil && !info.IsDir() {
			f, info, err := s.Open(paths[0], share)
			if err != nil {
				return err
			}
			defer f.Close()
			Attachment(w.Header(), path.Base(clean(paths[0])))
			http.ServeContent(Patient(w), r, "", info.ModTime(), f)
			return nil
		}
	}
	Attachment(w.Header(), ZipName(paths))
	w.Header().Set("Content-Type", "application/zip")
	if r.Method == http.MethodHead {
		return nil
	}
	_ = s.zipTo(r.Context(), Patient(w), take)
	return nil
}

// info is the plain file info of a readable path, following links.
func (s *Store) info(p string, share bool) (fs.FileInfo, error) {
	p, err := parse(p)
	if err != nil {
		return nil, err
	}
	if share {
		if err := s.MayShare(p); err != nil {
			return nil, err
		}
	}
	if s.hidden(real(p)) || inAny(real(p), kernelFolders) {
		return nil, ErrNotFound
	}
	info, err := os.Stat(p)
	return info, plain(err)
}

var packed = strings.Fields("mp4 mkv mov webm jpg jpeg png webp gif zip gz xz bz2 7z rar zst apk ipa docx xlsx pptx mp3 m4a ogg")

func (s *Store) zipTo(ctx context.Context, w io.Writer, take Take) error {
	z := zip.NewWriter(w)
	taken := map[string]bool{}
	add := func(p, name string, info fs.FileInfo) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, _, err := s.Open(p, take.Share)
		if err != nil {
			return nil
		}
		defer f.Close()
		head := &zip.FileHeader{Name: name, Modified: info.ModTime(), Method: zip.Deflate}
		if slices.Contains(packed, ext(name)) {
			head.Method = zip.Store
		}
		head.SetMode(info.Mode().Perm())
		out, err := z.CreateHeader(head)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, f)
		return err
	}
	for _, p := range take.Paths {
		p = clean(p)
		top := path.Base(p)
		for i := 2; taken[top]; i++ {
			top = path.Base(p) + " (" + itoa(i) + ")"
		}
		taken[top] = true
		if take.Flat {
			top = ""
		}
		root := real(p)
		if err := s.walk(root, func(at string, info fs.FileInfo) error {
			return add(at, strings.TrimPrefix(path.Join(top, strings.TrimPrefix(at, root)), "/"), info)
		}); err != nil {
			// Without its last part the zip is visibly broken, which is better than quietly short.
			return err
		}
	}
	return z.Close()
}

// Reader is what Send would send, for a copy to another server. A folder comes as a zip of its content.
func (s *Store) Reader(ctx context.Context, p string) (io.ReadCloser, error) {
	info, err := s.info(p, false)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		f, _, err := s.Open(p, false)
		return f, err
	}
	r, w := io.Pipe()
	go func() { _ = w.CloseWithError(s.zipTo(ctx, w, Take{Paths: []string{p}, Flat: true})) }()
	return r, nil
}
