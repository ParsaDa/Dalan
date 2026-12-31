package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/util/netsafe"
	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
)

const (
	// ChunkBytes is the most one upload request carries.
	ChunkBytes = 4 << 20
	uploadFor  = 7 * 24 * time.Hour
)

// UploadPlan names the file a browser is about to send.
type UploadPlan struct {
	Dir  string `json:"dir" example:"/srv/files"`
	Name string `json:"name" example:"holiday-video.mp4"`
	// Size is -1 when it is only known at the end.
	Size int64 `json:"size" example:"671088640"`
	// Modified tells two versions of a file apart when an upload is taken up again.
	Modified int64 `json:"modified" example:"1798700000000"`
	// Unzip opens what arrives as a folder: copies of folders between servers travel as one zip.
	Unzip bool `json:"unzip" example:"false"`
}

// FileUpload is how much of a file has arrived. The same plan finds the same upload again.
type FileUpload struct {
	Id       string `json:"id" example:"5f2b7c0e9d1a4b36"`
	Received int64  `json:"received" example:"8388608"`
}

func (s *Store) StartUpload(plan UploadPlan) (FileUpload, error) {
	dir, err := s.target(plan.Dir)
	if err != nil {
		return FileUpload{}, plain(err)
	}
	if err := checkName(plan.Name); err != nil {
		return FileUpload{}, err
	}
	if plan.Size < -1 {
		return FileUpload{}, errors.New("the size of the file is missing")
	}
	plan.Dir = dir
	raw, err := json.Marshal(plan)
	if err != nil {
		return FileUpload{}, err
	}
	sum := sha256.Sum256(raw)
	up := FileUpload{Id: hex.EncodeToString(sum[:16])}
	if info, err := os.Stat(s.state("uploads", up.Id+".part")); err == nil && plan.Size >= 0 && info.Size() <= plan.Size {
		up.Received = info.Size()
		return up, nil
	}
	if err := s.room(s.opt.Home, max(0, plan.Size)); err != nil {
		return FileUpload{}, err
	}
	if err := os.WriteFile(s.state("uploads", up.Id+".json"), raw, 0o600); err != nil {
		return FileUpload{}, plain(err)
	}
	return up, plain(os.WriteFile(s.state("uploads", up.Id+".part"), nil, 0o600))
}

func (s *Store) plan(id string) (UploadPlan, error) {
	var plan UploadPlan
	if _, err := hex.DecodeString(id); err != nil || len(id) != 32 {
		return plan, ErrNotFound
	}
	raw, err := os.ReadFile(s.state("uploads", id+".json"))
	if err != nil {
		return plan, errors.New("this upload is not there any more; start it again")
	}
	return plan, json.Unmarshal(raw, &plan)
}

// Append adds the next part. A part that is already there is answered with what has arrived,
// because the answer to it may have been lost on the way.
func (s *Store) Append(id string, offset int64, part []byte) (FileUpload, error) {
	plan, err := s.plan(id)
	if err != nil {
		return FileUpload{}, err
	}
	s.naming.Lock()
	defer s.naming.Unlock()
	f, err := os.OpenFile(s.state("uploads", id+".part"), os.O_WRONLY, 0)
	if err != nil {
		return FileUpload{}, plain(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return FileUpload{}, plain(err)
	}
	if offset != info.Size() {
		return FileUpload{Id: id, Received: info.Size()}, nil
	}
	if plan.Size >= 0 && offset+int64(len(part)) > plan.Size {
		return FileUpload{}, errors.New("the file changed while it was being sent; start it again")
	}
	n, err := f.WriteAt(part, offset)
	if err != nil {
		_ = f.Truncate(offset)
		return FileUpload{}, plain(err)
	}
	return FileUpload{Id: id, Received: offset + int64(n)}, nil
}

// FinishUpload puts a complete file in its folder, which takes a while on another disk.
func (s *Store) FinishUpload(id string) (FileJob, error) {
	plan, err := s.plan(id)
	if err != nil {
		return FileJob{}, err
	}
	part := s.state("uploads", id+".part")
	info, err := os.Stat(part)
	if err != nil {
		return FileJob{}, plain(err)
	}
	if plan.Size >= 0 && info.Size() != plan.Size {
		return FileJob{}, fmt.Errorf("only %d of %d bytes have arrived", info.Size(), plan.Size)
	}
	return s.Run("upload", plan.Name, func(ctx context.Context, report func(int64, int64)) (FileResult, error) {
		kind := opPlace
		if plan.Unzip {
			kind = opUnpack
		}
		made, err := s.place(ctx, kind, part, plan.Dir, plan.Name, report)
		if err != nil {
			return FileResult{}, err
		}
		return FileResult{Made: []string{made}}, os.RemoveAll(s.state("uploads", id+".json"))
	})
}

func (s *Store) place(ctx context.Context, kind, from, dir, name string, report progress) (string, error) {
	if err := os.Chmod(from, fileMode); err != nil {
		return "", plain(err)
	}
	defer s.changed()
	res, err := s.step(ctx, Op{Kind: kind, Paths: []string{from}, To: dir, Name: name}, report)
	if err != nil {
		return "", err
	}
	return res.Made[0], nil
}

func (s *Store) CancelUpload(id string) error {
	if _, err := s.plan(id); err != nil {
		return err
	}
	return plain(errors.Join(os.Remove(s.state("uploads", id+".json")), os.Remove(s.state("uploads", id+".part"))))
}

var fetchClient = &http.Client{Transport: &http.Transport{
	Proxy: nil, DialContext: netsafe.SSRFGuardedDialContext, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: 30 * time.Second,
}}

// fetch downloads a link to this server. Addresses of private networks are refused.
func (s *Store) fetch(ctx context.Context, op Op, report progress) (FileResult, error) {
	dir, err := s.target(op.To)
	if err != nil {
		return FileResult{}, plain(err)
	}
	link, err := url.Parse(op.URL)
	if err != nil || (link.Scheme != "http" && link.Scheme != "https") || link.Host == "" {
		return FileResult{}, errors.New("paste a full link that starts with http:// or https://")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link.String(), nil)
	if err != nil {
		return FileResult{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := fetchClient.Do(req) //nolint:bodyclose // closed below, once the answer is known to be there
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return FileResult{}, fmt.Errorf("this server could not open the link: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return FileResult{}, fmt.Errorf("the link answered %s", resp.Status)
	}
	if err := s.room(s.opt.Home, max(0, resp.ContentLength)); err != nil {
		return FileResult{}, err
	}
	name := fetchedName(resp)
	part := s.state("uploads", random.Seq(16)+".fetch")
	defer os.Remove(part)
	done, checked := int64(0), int64(0)
	body := countingReader{ctx, resp.Body, func(n int64) { done += n; report(done, max(0, resp.ContentLength)) }}
	// A link without a length must not fill the disk either.
	guarded := readerFunc(func(b []byte) (int, error) {
		if done-checked > 64<<20 {
			checked = done
			if err := s.room(s.opt.Home, 0); err != nil {
				return 0, err
			}
		}
		return body.Read(b)
	})
	if err := writeNew(part, guarded, fileMode); err != nil {
		return FileResult{}, plain(err)
	}
	made, err := s.place(ctx, opPlace, part, dir, name, report)
	return FileResult{Made: []string{made}}, err
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

func fetchedName(resp *http.Response) string {
	if name := dispositionName(resp.Header.Get("Content-Disposition")); checkName(name) == nil {
		return name
	}
	if name := path.Base(resp.Request.URL.Path); checkName(name) == nil {
		return name
	}
	return "download"
}
