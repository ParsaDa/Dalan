package controller

import (
	"errors"
	"io"
	"net/http"
	"path"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/files"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

const chunkPatience = 5 * time.Minute

// FilesController is the file manager: the files of this server and its nodes, and the links to them.
type FilesController struct {
	files    service.FileService
	shares   service.FileShareService
	users    panel.UserService
	activity service.ActivityService
}

func NewFilesController(g *gin.RouterGroup) *FilesController {
	a := &FilesController{}
	g.GET("/servers", a.servers)
	g.GET("/list", a.list)
	g.GET("/stat", a.stat)
	g.GET("/find", a.find)
	g.GET("/space", a.space)
	g.GET("/text", a.text)
	g.GET("/thumb", a.thumb)
	g.GET("/download", a.download)
	g.GET("/trash", a.trash)
	g.GET("/jobs", a.jobs)
	g.POST("/jobs/cancel", a.cancelJob)
	g.POST("/change", a.change)
	g.POST("/send", a.send)
	g.POST("/upload/start", a.startUpload)
	g.POST("/upload/chunk", a.chunk)
	g.POST("/upload/finish", a.finishUpload)
	g.POST("/upload/cancel", a.cancelUpload)
	g.POST("/unlock", a.unlock)
	g.POST("/lock", a.lock)
	g.GET("/shares", a.listShares)
	g.POST("/share", a.share)
	g.POST("/share/stop", a.stopShare)
	return a
}

// answer sends a plain message for an error: these are written for the person reading them.
func answer(c *gin.Context, obj any, err error) {
	if err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	jsonObj(c, obj, nil)
}

// on finds the server a request is about, or answers with why it can't.
func (a *FilesController) on(c *gin.Context, server string) (service.FileHost, int, bool) {
	host, node, err := a.files.On(server)
	if err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return nil, 0, false
	}
	return host, node, true
}

func bind(c *gin.Context, req any) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return false
	}
	return true
}

func (a *FilesController) record(c *gin.Context, action, target string, node int) {
	actor := model.ActorYou
	if c.GetBool("api_authed") {
		actor = model.ActorAPI
	}
	a.activity.Record(actor, action, target, node)
}

func (a *FilesController) servers(c *gin.Context) {
	servers, err := a.files.Servers()
	answer(c, servers, err)
}

func (a *FilesController) list(c *gin.Context) {
	if host, _, ok := a.on(c, c.Query("server")); ok {
		out, err := host.List(c.Request.Context(), c.Query("path"))
		answer(c, out, err)
	}
}

func (a *FilesController) stat(c *gin.Context) {
	if host, _, ok := a.on(c, c.Query("server")); ok {
		out, err := host.Stat(c.Request.Context(), c.Query("path"), c.Query("share") == "true")
		answer(c, out, err)
	}
}

func (a *FilesController) find(c *gin.Context) {
	if host, _, ok := a.on(c, c.Query("server")); ok {
		out, err := host.Find(c.Request.Context(), c.Query("kind"))
		answer(c, out, err)
	}
}

func (a *FilesController) space(c *gin.Context) {
	if host, _, ok := a.on(c, c.Query("server")); ok {
		out, err := host.Space(c.Request.Context())
		answer(c, out, err)
	}
}

func (a *FilesController) text(c *gin.Context) {
	if host, _, ok := a.on(c, c.Query("server")); ok {
		out, err := host.Text(c.Request.Context(), c.Query("path"))
		answer(c, out, err)
	}
}

func (a *FilesController) trash(c *gin.Context) {
	if host, _, ok := a.on(c, c.Query("server")); ok {
		out, err := host.Trash(c.Request.Context())
		answer(c, out, err)
	}
}

func (a *FilesController) jobs(c *gin.Context) {
	if host, _, ok := a.on(c, c.Query("server")); ok {
		out, err := host.Jobs(c.Request.Context())
		answer(c, out, err)
	}
}

// refuse answers a request for a file, where a 200 would be saved as if it were the file.
func refuse(c *gin.Context, err error) {
	for _, h := range []string{"Content-Disposition", "Content-Type", "Cache-Control"} {
		c.Writer.Header().Del(h)
	}
	pureJsonMsg(c, http.StatusUnprocessableEntity, false, err.Error())
}

func (a *FilesController) thumb(c *gin.Context) {
	host, _, err := a.files.On(c.Query("server"))
	if err == nil {
		middleware.ReleaseDatabaseWork(c)
		err = host.Thumb(c.Writer, c.Request, c.Query("path"))
	}
	if err != nil {
		refuse(c, err)
	}
}

func (a *FilesController) download(c *gin.Context) {
	host, _, err := a.files.On(c.Query("server"))
	if err == nil {
		// A download may take hours, and a database restore waits for every request that holds the database.
		middleware.ReleaseDatabaseWork(c)
		err = host.Send(c.Writer, c.Request, files.Take{Paths: c.QueryArray("path"), Share: c.Query("share") == "true", Flat: c.Query("flat") == "true"})
	}
	if err != nil {
		refuse(c, err)
	}
}

func (a *FilesController) cancelJob(c *gin.Context) {
	var req struct {
		Server string `json:"server"`
		Id     string `json:"id"`
	}
	if !bind(c, &req) {
		return
	}
	if host, _, ok := a.on(c, req.Server); ok {
		answer(c, nil, host.CancelJob(c.Request.Context(), req.Id))
	}
}

// Changes worth a line in the activity log, by the kind of the change.
var fileActions = map[string]string{
	files.OpFolder: "file.folder", files.OpRename: "file.rename", files.OpMove: "file.move", files.OpCopy: "file.copy",
	files.OpDelete: "file.delete", files.OpText: "file.edit", files.OpMode: "file.mode", files.OpUnzip: "file.unzip",
	files.OpRestore: "file.restore", files.OpPurge: "file.purge", files.OpFetch: "file.fetch",
}

func (a *FilesController) change(c *gin.Context) {
	var req struct {
		Server string   `json:"server"`
		Change files.Op `json:"change"`
	}
	if !bind(c, &req) {
		return
	}
	host, node, ok := a.on(c, req.Server)
	if !ok {
		return
	}
	job, err := host.Change(c.Request.Context(), req.Change)
	if err == nil && job.State != files.JobFailed {
		target := path.Join(req.Change.To, req.Change.Name)
		switch {
		case req.Change.Kind == files.OpFetch:
			target = req.Change.URL
		case req.Change.Kind == files.OpRestore || req.Change.Kind == files.OpPurge:
			target = strconv.Itoa(len(req.Change.Paths))
		case len(req.Change.Paths) > 0:
			target = req.Change.Paths[0]
			if more := len(req.Change.Paths) - 1; more > 0 {
				target += " +" + strconv.Itoa(more)
			}
		}
		a.record(c, fileActions[req.Change.Kind], target, node)
	}
	answer(c, job, err)
}

func (a *FilesController) send(c *gin.Context) {
	var req struct {
		Server   string   `json:"server"`
		Paths    []string `json:"paths"`
		ToServer string   `json:"toServer"`
		To       string   `json:"to"`
	}
	if !bind(c, &req) {
		return
	}
	from, _, ok := a.on(c, req.Server)
	if !ok {
		return
	}
	to, node, ok := a.on(c, req.ToServer)
	if !ok {
		return
	}
	job, err := a.files.Send(from, req.Paths, to, req.To)
	if err == nil && job.State != files.JobFailed {
		a.record(c, "file.copy", path.Join(req.To, path.Base(req.Paths[0])), node)
	}
	answer(c, job, err)
}

func (a *FilesController) startUpload(c *gin.Context) {
	var req struct {
		Server string           `json:"server"`
		Plan   files.UploadPlan `json:"plan"`
	}
	if !bind(c, &req) {
		return
	}
	if host, _, ok := a.on(c, req.Server); ok {
		up, err := host.StartUpload(c.Request.Context(), req.Plan)
		answer(c, up, err)
	}
}

func (a *FilesController) chunk(c *gin.Context) {
	offset, err := strconv.ParseInt(c.Query("offset"), 10, 64)
	if err != nil {
		pureJsonMsg(c, http.StatusOK, false, "the place of this part is missing")
		return
	}
	host, _, ok := a.on(c, c.Query("server"))
	if !ok {
		return
	}
	middleware.ReleaseDatabaseWork(c)
	// Slow lines need longer than the server's limit for a part.
	deadlines := http.NewResponseController(c.Writer)
	_ = deadlines.SetReadDeadline(time.Now().Add(chunkPatience))
	_ = deadlines.SetWriteDeadline(time.Now().Add(2 * chunkPatience))
	part, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, files.ChunkBytes))
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			err = errors.New("this part is too big")
		}
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	up, err := host.Append(c.Request.Context(), c.Query("id"), offset, part)
	answer(c, up, err)
}

type uploadRef struct {
	Server string `json:"server"`
	Id     string `json:"id"`
	// Path is only for the activity log; the server knows where the upload goes.
	Path string `json:"path"`
}

func (a *FilesController) finishUpload(c *gin.Context) {
	var req uploadRef
	if !bind(c, &req) {
		return
	}
	host, node, ok := a.on(c, req.Server)
	if !ok {
		return
	}
	job, err := host.FinishUpload(c.Request.Context(), req.Id)
	if err == nil && job.State != files.JobFailed && req.Path != "" {
		a.record(c, "file.upload", req.Path, node)
	}
	answer(c, job, err)
}

func (a *FilesController) cancelUpload(c *gin.Context) {
	var req uploadRef
	if !bind(c, &req) {
		return
	}
	if host, _, ok := a.on(c, req.Server); ok {
		answer(c, nil, host.CancelUpload(c.Request.Context(), req.Id))
	}
}

// confirmed checks the password again. The panel that manages this node did that itself.
func (a *FilesController) confirmed(c *gin.Context, password string) error {
	if c.GetBool("api_authed") {
		return nil
	}
	user := session.GetLoginUser(c)
	if user == nil {
		return errors.New("log in again")
	}
	ip := getRemoteIp(c)
	if _, ok := defaultLoginLimiter.allow(ip, user.Username); !ok {
		return errors.New("too many wrong passwords; try again later")
	}
	if _, err := a.users.CheckPassword(user.Username, password); err != nil {
		defaultLoginLimiter.registerFailure(ip, user.Username)
		return errors.New("that is not the panel password")
	}
	defaultLoginLimiter.registerSuccess(ip, user.Username)
	return nil
}

func (a *FilesController) unlock(c *gin.Context) {
	var req struct {
		Server   string `json:"server"`
		Password string `json:"password"`
	}
	if !bind(c, &req) {
		return
	}
	if err := a.confirmed(c, req.Password); err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	host, node, ok := a.on(c, req.Server)
	if !ok {
		return
	}
	err := host.SetUnlocked(c.Request.Context(), true)
	if err == nil {
		a.record(c, "file.unlock", "", node)
	}
	answer(c, nil, err)
}

func (a *FilesController) lock(c *gin.Context) {
	var req struct {
		Server string `json:"server"`
	}
	if !bind(c, &req) {
		return
	}
	if host, _, ok := a.on(c, req.Server); ok {
		answer(c, nil, host.SetUnlocked(c.Request.Context(), false))
	}
}

func (a *FilesController) listShares(c *gin.Context) {
	list, err := a.shares.List(c.Request.Context(), resolveHost(c))
	answer(c, list, err)
}

func (a *FilesController) share(c *gin.Context) {
	var req service.FileShareRequest
	if !bind(c, &req) {
		return
	}
	host, node, ok := a.on(c, req.Server)
	if !ok {
		return
	}
	made, err := a.shares.Create(c.Request.Context(), host, node, resolveHost(c), req)
	if err == nil {
		a.record(c, "file.share", made.Path, node)
	}
	answer(c, made, err)
}

func (a *FilesController) stopShare(c *gin.Context) {
	var req struct {
		Id int `json:"id"`
	}
	if !bind(c, &req) {
		return
	}
	row, err := a.shares.Stop(c.Request.Context(), req.Id)
	if err == nil {
		a.record(c, "file.unshare", row.Path, row.NodeId)
	}
	answer(c, nil, err)
}
