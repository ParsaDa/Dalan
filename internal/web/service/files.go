package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/files"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
)

// FileHost is the file manager of one server, this one or a node.
type FileHost interface {
	List(ctx context.Context, dir string) (files.FileListing, error)
	Stat(ctx context.Context, p string, share bool) (files.FileEntry, error)
	Find(ctx context.Context, kind string) ([]files.FileEntry, error)
	Space(ctx context.Context) (files.FileSpace, error)
	Text(ctx context.Context, p string) (files.FileText, error)
	Change(ctx context.Context, op files.Op) (files.FileJob, error)
	Jobs(ctx context.Context) ([]files.FileJob, error)
	CancelJob(ctx context.Context, id string) error
	StartUpload(ctx context.Context, plan files.UploadPlan) (files.FileUpload, error)
	Append(ctx context.Context, id string, offset int64, part []byte) (files.FileUpload, error)
	FinishUpload(ctx context.Context, id string) (files.FileJob, error)
	CancelUpload(ctx context.Context, id string) error
	Trash(ctx context.Context) ([]files.TrashedFile, error)
	// SetUnlocked opens the system folders for 15 minutes, or closes them.
	SetUnlocked(ctx context.Context, open bool) error
	Send(w http.ResponseWriter, r *http.Request, take files.Take) error
	Thumb(w http.ResponseWriter, r *http.Request, p string) error
	Reader(ctx context.Context, p string) (io.ReadCloser, error)
}

// FileService finds the file manager of a server by its key.
type FileService struct {
	tunnels TunnelService
	nodes   NodeService
	shares  FileShareService
}

var localStores = struct {
	mu   sync.Mutex
	list map[string]*files.Store
}{list: map[string]*files.Store{}}

func openLocalFiles() (*files.Store, error) {
	home := config.GetFilesFolder()
	localStores.mu.Lock()
	defer localStores.mu.Unlock()
	if store := localStores.list[home]; store != nil {
		return store, nil
	}
	store, err := files.New(files.Options{
		Home:      home,
		PanelData: []string{config.GetDBFolderPath(), path.Dir(config.GetNodeTokenKeyFile())},
		Secrets:   append([]string{config.GetBinFolderPath()}, config.GetEnvFilePaths()...),
	})
	if err == nil {
		localStores.list[home] = store
	}
	return store, err
}

func (s *FileService) Servers() ([]DNSServer, error) {
	servers := []DNSServer{{Key: SitePathDirect}}
	nodes, err := s.nodes.ListOperational()
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		if n.Enable {
			servers = append(servers, DNSServer{Key: serverKey(n.Id), Name: n.Name})
		}
	}
	return servers, nil
}

func serverKey(nodeID int) string {
	if nodeID == 0 {
		return SitePathDirect
	}
	return SitePathNode + ":" + strconv.Itoa(nodeID)
}

// On returns the file manager of a server and the id of its node, 0 for this server.
func (s *FileService) On(server string) (FileHost, int, error) {
	id, remote, err := onNode(server)
	if err != nil {
		return nil, 0, err
	}
	if !remote {
		store, err := openLocalFiles()
		if err != nil {
			return nil, 0, err
		}
		return localFiles{store, &s.shares}, 0, nil
	}
	node, err := s.tunnels.remoteFor(id)
	if err != nil {
		return nil, 0, err
	}
	return nodeFiles{node, id, &s.shares}, id, nil
}

// CleanFiles empties the old trash of this server and forgets links that ended a week ago.
func (s *FileService) CleanFiles() error {
	store, err := openLocalFiles()
	if err != nil {
		return err
	}
	store.Clean()
	return s.shares.forgetEnded(time.Now().Add(-7 * 24 * time.Hour))
}

type localFiles struct {
	store  *files.Store
	shares *FileShareService
}

func (h localFiles) List(_ context.Context, dir string) (files.FileListing, error) {
	if dir == "" {
		dir = h.store.Home()
	}
	return h.store.List(dir)
}

func (h localFiles) Stat(_ context.Context, p string, share bool) (files.FileEntry, error) {
	return h.store.Stat(p, share)
}

func (h localFiles) Find(_ context.Context, kind string) ([]files.FileEntry, error) {
	return h.store.Find(kind)
}

func (h localFiles) Space(context.Context) (files.FileSpace, error) { return h.store.Space() }

func (h localFiles) Text(_ context.Context, p string) (files.FileText, error) {
	return h.store.ReadText(p)
}

func (h localFiles) Change(_ context.Context, op files.Op) (files.FileJob, error) {
	return h.store.Change(op, func(res files.FileResult) { h.shares.follow(0, res.Moved) })
}

func (h localFiles) Jobs(context.Context) ([]files.FileJob, error) { return h.store.Jobs(), nil }

func (h localFiles) CancelJob(_ context.Context, id string) error {
	h.store.CancelJob(id)
	return nil
}

func (h localFiles) StartUpload(_ context.Context, plan files.UploadPlan) (files.FileUpload, error) {
	return h.store.StartUpload(plan)
}

func (h localFiles) Append(_ context.Context, id string, offset int64, part []byte) (files.FileUpload, error) {
	return h.store.Append(id, offset, part)
}

func (h localFiles) FinishUpload(_ context.Context, id string) (files.FileJob, error) {
	return h.store.FinishUpload(id)
}

func (h localFiles) CancelUpload(_ context.Context, id string) error { return h.store.CancelUpload(id) }

func (h localFiles) Trash(context.Context) ([]files.TrashedFile, error) { return h.store.Trash() }

func (h localFiles) SetUnlocked(_ context.Context, open bool) error {
	if open {
		h.store.Unlock()
	} else {
		h.store.Lock()
	}
	return nil
}

func (h localFiles) Send(w http.ResponseWriter, r *http.Request, take files.Take) error {
	return h.store.Send(w, r, take)
}

func (h localFiles) Thumb(w http.ResponseWriter, r *http.Request, p string) error {
	return h.store.Thumb(w, r, p)
}

func (h localFiles) Reader(ctx context.Context, p string) (io.ReadCloser, error) {
	return h.store.Reader(ctx, p)
}

type nodeFiles struct {
	node   *runtime.Remote
	id     int
	shares *FileShareService
}

func (h nodeFiles) List(ctx context.Context, dir string) (out files.FileListing, err error) {
	err = h.node.FilesCall(ctx, "list", url.Values{"path": {dir}}, nil, &out)
	return out, err
}

func (h nodeFiles) Stat(ctx context.Context, p string, share bool) (out files.FileEntry, err error) {
	err = h.node.FilesCall(ctx, "stat", url.Values{"path": {p}, "share": {strconv.FormatBool(share)}}, nil, &out)
	return out, err
}

func (h nodeFiles) Find(ctx context.Context, kind string) (out []files.FileEntry, err error) {
	err = h.node.FilesCall(ctx, "find", url.Values{"kind": {kind}}, nil, &out)
	return out, err
}

func (h nodeFiles) Space(ctx context.Context) (out files.FileSpace, err error) {
	err = h.node.FilesCall(ctx, "space", nil, nil, &out)
	return out, err
}

func (h nodeFiles) Text(ctx context.Context, p string) (out files.FileText, err error) {
	err = h.node.FilesCall(ctx, "text", url.Values{"path": {p}}, nil, &out)
	return out, err
}

func (h nodeFiles) Change(ctx context.Context, op files.Op) (out files.FileJob, err error) {
	err = h.node.FilesCall(ctx, "change", nil, map[string]any{"change": op}, &out)
	h.shares.follow(h.id, out.Result.Moved)
	return out, err
}

func (h nodeFiles) Jobs(ctx context.Context) (out []files.FileJob, err error) {
	err = h.node.FilesCall(ctx, "jobs", nil, nil, &out)
	return out, err
}

func (h nodeFiles) CancelJob(ctx context.Context, id string) error {
	return h.node.FilesCall(ctx, "jobs/cancel", nil, map[string]any{"id": id}, nil)
}

func (h nodeFiles) StartUpload(ctx context.Context, plan files.UploadPlan) (out files.FileUpload, err error) {
	err = h.node.FilesCall(ctx, "upload/start", nil, map[string]any{"plan": plan}, &out)
	return out, err
}

func (h nodeFiles) Append(ctx context.Context, id string, offset int64, part []byte) (files.FileUpload, error) {
	return h.node.FilesAppend(ctx, id, offset, part)
}

func (h nodeFiles) FinishUpload(ctx context.Context, id string) (out files.FileJob, err error) {
	err = h.node.FilesCall(ctx, "upload/finish", nil, map[string]any{"id": id}, &out)
	return out, err
}

func (h nodeFiles) CancelUpload(ctx context.Context, id string) error {
	return h.node.FilesCall(ctx, "upload/cancel", nil, map[string]any{"id": id}, nil)
}

func (h nodeFiles) Trash(ctx context.Context) (out []files.TrashedFile, err error) {
	err = h.node.FilesCall(ctx, "trash", nil, nil, &out)
	return out, err
}

func (h nodeFiles) SetUnlocked(ctx context.Context, open bool) error {
	route := "lock"
	if open {
		route = "unlock"
	}
	return h.node.FilesCall(ctx, route, nil, map[string]any{}, nil)
}

func (h nodeFiles) Send(w http.ResponseWriter, r *http.Request, take files.Take) error {
	return h.relay(w, r, "download", url.Values{
		"path": take.Paths, "share": {strconv.FormatBool(take.Share)}, "flat": {strconv.FormatBool(take.Flat)},
	})
}

func (h nodeFiles) Thumb(w http.ResponseWriter, r *http.Request, p string) error {
	return h.relay(w, r, "thumb", url.Values{"path": {p}})
}

func (h nodeFiles) Reader(ctx context.Context, p string) (io.ReadCloser, error) {
	resp, err := h.node.FilesOpen(ctx, "download", url.Values{"path": {p}, "flat": {"true"}}, nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// relay passes a download of the node on while it arrives.
func (h nodeFiles) relay(w http.ResponseWriter, r *http.Request, route string, query url.Values) error {
	resp, err := h.node.FilesOpen(r.Context(), route, query, r.Header)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	for _, name := range []string{
		"Content-Type", "Content-Disposition", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified",
		"X-Content-Type-Options", "Content-Security-Policy", "Cache-Control",
	} {
		if v := resp.Header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	out := files.Patient(w)
	out.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return nil
	}
	// Too late for an answer once bytes went out: a file ends short of its length, a zip without its end.
	if _, err := io.Copy(struct{ io.Writer }{out}, resp.Body); err != nil && r.Context().Err() == nil {
		logger.Warning("files: a download from a node broke off:", err)
	}
	return nil
}

// Send copies entries to a folder of another server, as a job of this one.
func (s *FileService) Send(from FileHost, paths []string, to FileHost, dir string) (files.FileJob, error) {
	if len(paths) == 0 {
		return files.FileJob{}, files.ErrNotFound
	}
	store, err := openLocalFiles()
	if err != nil {
		return files.FileJob{}, err
	}
	name := path.Base(paths[0])
	return store.Run("send", name, func(ctx context.Context, report func(int64, int64)) (files.FileResult, error) {
		var res files.FileResult
		var total, done int64
		entries := make([]files.FileEntry, len(paths))
		for i, p := range paths {
			if entries[i], err = from.Stat(ctx, p, false); err != nil {
				return res, err
			}
			total += entries[i].Size
		}
		for _, e := range entries {
			made, err := sendOne(ctx, from, e, to, dir, func(n int) { done += int64(n); report(min(done, total), total) })
			if err != nil {
				return res, err
			}
			res.Made = append(res.Made, made...)
		}
		return res, nil
	})
}

func sendOne(ctx context.Context, from FileHost, e files.FileEntry, to FileHost, dir string, sent func(int)) ([]string, error) {
	plan := files.UploadPlan{Dir: dir, Name: e.Name, Size: e.Size, Modified: time.Now().UnixNano()}
	if e.Dir {
		plan.Size, plan.Unzip = -1, true
	}
	up, err := to.StartUpload(ctx, plan)
	if err != nil {
		return nil, err
	}
	finished := false
	defer func() {
		if !finished {
			tidy, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			_ = to.CancelUpload(tidy, up.Id)
		}
	}()
	in, err := from.Reader(ctx, e.Path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	part := make([]byte, files.ChunkBytes)
	for {
		n, err := io.ReadFull(in, part)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, err
		}
		if n > 0 {
			got, err := to.Append(ctx, up.Id, up.Received, part[:n])
			if err != nil {
				return nil, err
			}
			if got.Received != up.Received+int64(n) {
				return nil, errors.New("the copy got out of step; try again")
			}
			up = got
			sent(n)
		}
		if err != nil {
			break
		}
	}
	job, err := to.FinishUpload(ctx, up.Id)
	if err != nil {
		return nil, err
	}
	finished = true
	return awaitJob(ctx, to, job)
}

func awaitJob(ctx context.Context, host FileHost, job files.FileJob) ([]string, error) {
	for {
		switch job.State {
		case files.JobDone:
			return job.Result.Made, nil
		case files.JobFailed:
			return nil, errors.New(job.Error)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
		list, err := host.Jobs(ctx)
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(list, func(j files.FileJob) bool { return j.Id == job.Id })
		if at < 0 {
			return nil, errors.New("the server restarted before the copy was in its place")
		}
		job = list[at]
	}
}
