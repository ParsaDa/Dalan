package sub

import (
	"embed"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nicksnyder/go-i18n/v2/i18n"

	"github.com/mhsanaei/3x-ui/v3/internal/files"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

//go:embed share.html share_art/*.svg
var shareFS embed.FS

var sharePage = template.Must(template.ParseFS(shareFS, "share.html"))

// shareGuests answers the download links of the file manager. A link that does not work falls through
// to the server's own 404, so a scanner can't tell that there are links at all.
type shareGuests struct {
	shares service.FileShareService
	files  service.FileService
}

func (g *shareGuests) serve(c *gin.Context) {
	rest, ok := strings.CutPrefix(c.Request.URL.Path, service.SharePath)
	if !ok {
		return
	}
	token, rest, download := strings.Cut(rest, "/")
	if download {
		ticket, _, _ := strings.Cut(rest, "/")
		g.download(c, token, ticket)
		return
	}
	visit, err := g.shares.Open(token)
	if err != nil {
		return
	}
	defer c.Abort()
	page := guestPage{Locked: visit.NeedsPassword()}
	if page.Locked && c.Request.Method == http.MethodPost {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
		switch err := visit.CheckPassword(c.PostForm("password")); {
		case err == nil:
			page.Locked = false
		case errors.Is(err, service.ErrShareTooMany):
			page.Problem = "tooMany"
		default:
			page.Problem = "wrong"
		}
	}
	if !page.Locked {
		ticket, err := visit.Ticket()
		if err != nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		page.Name, page.Size = visit.Name(), common.FormatTraffic(visit.Size())
		page.Href = path.Join(service.SharePath, token, ticket) + "/" + url.PathEscape(visit.Name())
		page.Art, page.Left, page.Unit = shareArt(visit.Name()), 0, ""
		if visit.ExpiresAt() != 0 {
			page.Left, page.Unit = timeLeft(time.Until(time.Unix(visit.ExpiresAt(), 0)))
		}
	}
	page.show(c)
}

func (g *shareGuests) download(c *gin.Context, token, ticket string) {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		return
	}
	visit, use, err := g.shares.Redeem(token, ticket)
	if err != nil {
		return
	}
	defer c.Abort()
	server, take := visit.Take()
	host, _, err := g.files.On(server)
	if err != nil {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	middleware.ReleaseDatabaseWork(c)
	c.Header("X-Robots-Tag", "noindex")
	w := &countedWriter{ResponseWriter: c.Writer}
	defer func() { g.shares.Sent(use, w.sent) }()
	if err := host.Send(w, c.Request, take); err != nil {
		logger.Warning("files: a shared link could not be served:", err)
		c.AbortWithStatus(http.StatusServiceUnavailable)
	}
}

type countedWriter struct {
	http.ResponseWriter
	sent int64
}

func (w *countedWriter) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	w.sent += int64(n)
	return n, err
}

func (w *countedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type guestPage struct {
	Locked  bool
	Problem string
	Name    string
	Size    string
	Href    string
	Art     template.HTML
	Left    int
	Unit    string

	Lang string
	RTL  bool
	Say  func(key string) string
}

func (p guestPage) show(c *gin.Context) {
	value, _ := c.Get("localizer")
	words, _ := value.(*i18n.Localizer)
	p.Lang = "en"
	p.Say = func(key string) string {
		if words == nil {
			return key
		}
		text, tag, err := words.LocalizeWithTag(&i18n.LocalizeConfig{MessageID: "files.guest." + key})
		if err != nil {
			return key
		}
		p.Lang = tag.String()
		return text
	}
	p.Say("download")
	p.RTL = strings.HasPrefix(p.Lang, "fa") || strings.HasPrefix(p.Lang, "ar")
	h := c.Writer.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	c.Status(http.StatusOK)
	if err := sharePage.Execute(c.Writer, p); err != nil {
		logger.Warning("files: guest page:", err)
	}
}

func timeLeft(d time.Duration) (int, string) {
	switch {
	case d >= 48*time.Hour:
		return int(d.Hours()) / 24, "days"
	case d >= 2*time.Hour:
		return int(d.Hours()), "hours"
	}
	return max(1, int(d.Minutes())), "minutes"
}

// shareArt draws the kind of the file, as the panel does.
func shareArt(name string) template.HTML {
	art, ext := "text", strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
	switch files.KindOf(name) {
	case files.KindVideo:
		art = "film"
	case files.KindPhotos:
		art = "photo"
	case files.KindApps:
		art = "program"
		if ext == "apk" || ext == "ipa" || ext == "aab" || ext == "xapk" || ext == "apks" {
			art = "app"
		}
	case files.KindArchives:
		art = "archive"
		switch ext {
		case "iso", "img":
			art = "disc"
		case "db", "sql":
			art = "database"
		case "bin", "dat":
			art = "data"
		}
	}
	if ext == "pdf" {
		art = "pdf"
	}
	raw, err := shareFS.ReadFile("share_art/" + art + ".svg")
	if err != nil {
		return ""
	}
	return template.HTML(raw) // #nosec G203 -- one of the drawings built into the program
}
