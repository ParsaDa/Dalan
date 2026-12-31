package sub

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/files"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

type shareLab struct {
	t      *testing.T
	home   string
	files  service.FileService
	shares service.FileShareService
	site   *httptest.Server
}

func newShareLab(t *testing.T) *shareLab {
	t.Helper()
	initSubDB(t)
	home := t.TempDir()
	t.Setenv("XUI_FILES_FOLDER", home)
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use((&shareGuests{}).serve)
	l := &shareLab{t: t, home: home, site: httptest.NewServer(engine)}
	t.Cleanup(l.site.Close)
	return l
}

func (l *shareLab) share(name, text string, req service.FileShareRequest) (service.FileShareView, string) {
	l.t.Helper()
	req.Path = filepath.Join(l.home, name)
	if err := os.WriteFile(req.Path, []byte(text), 0o600); err != nil {
		l.t.Fatal(err)
	}
	host, node, err := l.files.On("direct")
	if err != nil {
		l.t.Fatal(err)
	}
	made, err := l.shares.Create(context.Background(), host, node, "panel.example.com", req)
	if err != nil {
		l.t.Fatal(err)
	}
	u, err := url.Parse(made.URL)
	if err != nil || u.Host != "panel.example.com:2096" {
		l.t.Fatalf("the link is %q, want it on the subscription server", made.URL)
	}
	return made, u.Path
}

func (l *shareLab) ask(req *http.Request) (int, string) {
	l.t.Helper()
	resp, err := l.site.Client().Do(req)
	if err != nil {
		l.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func (l *shareLab) get(at string) (int, string) {
	l.t.Helper()
	req, err := http.NewRequest(http.MethodGet, l.site.URL+at, nil)
	if err != nil {
		l.t.Fatal(err)
	}
	return l.ask(req)
}

func (l *shareLab) post(at, password string) (int, string) {
	l.t.Helper()
	req, err := http.NewRequest(http.MethodPost, l.site.URL+at, strings.NewReader(url.Values{"password": {password}}.Encode()))
	if err != nil {
		l.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return l.ask(req)
}

var downloadHref = regexp.MustCompile(`class="go" href="([^"]+)"`)

func hrefIn(page string) string {
	if m := downloadHref.FindStringSubmatch(page); m != nil {
		return m[1]
	}
	return ""
}

func TestShareOnceCanBeResumedButNotTakenTwice(t *testing.T) {
	l := newShareLab(t)
	_, at := l.share("a guide.pdf", "0123456789", service.FileShareRequest{Hours: 1, MaxDownloads: 1})
	_, first := l.get(at)
	_, second := l.get(at)
	if strings.Contains(first, "Dalan") || !strings.Contains(first, "a guide.pdf") {
		t.Fatalf("guest page = %s", first)
	}
	if code, body := l.get(hrefIn(first)); code != http.StatusOK || body != "0123456789" {
		t.Fatalf("download = %d %q", code, body)
	}
	req, err := http.NewRequest(http.MethodGet, l.site.URL+hrefIn(first), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=4-")
	if code, body := l.ask(req); code != http.StatusPartialContent || body != "456789" {
		t.Errorf("going on after a break = %d %q", code, body)
	}
	missing, nothing := l.get("/f/unknown")
	for name, at := range map[string]string{"a second guest": hrefIn(second), "the used-up link": at, "a forged ticket": at + "/x.9999999999.00/a"} {
		if code, body := l.get(at); code != missing || body != nothing {
			t.Errorf("%s = %d %q, want the same answer as an unknown address", name, code, body)
		}
	}
	var row model.FileShare
	if err := database.GetDB().First(&row).Error; err != nil || row.Downloads != 1 {
		t.Errorf("counted %d downloads (%v), want 1", row.Downloads, err)
	}
}

func TestSharePasswordLocksAfterFiveTries(t *testing.T) {
	l := newShareLab(t)
	made, at := l.share("film.mkv", "film", service.FileShareRequest{Password: true})
	if !regexp.MustCompile(`^[a-z]+-\d\d-[a-z]+$`).MatchString(made.Password) {
		t.Fatalf("password = %q", made.Password)
	}
	if _, page := l.get(at); strings.Contains(page, "film.mkv") || hrefIn(page) != "" {
		t.Fatalf("the name or the file shows before the password: %s", page)
	}
	if _, page := l.post(at, " "+strings.ToUpper(made.Password)+" "); hrefIn(page) == "" {
		t.Fatalf("the right password was refused: %s", page)
	}
	for i := range 5 {
		_, page := l.post(at, "wrong")
		want := "wrong"
		if i == 4 {
			want = "tooMany"
		}
		if !strings.Contains(page, `role="alert">`+want+`<`) {
			t.Fatalf("try %d = %s", i+1, page)
		}
	}
	if _, page := l.post(at, made.Password); hrefIn(page) != "" {
		t.Error("the right password opened a locked link")
	}
}

func TestShareEndsWithItsTimeItsFileAndItsOwnersWord(t *testing.T) {
	l := newShareLab(t)
	ctx := context.Background()
	timed, timedAt := l.share("timed.txt", "x", service.FileShareRequest{Hours: 1})
	_, page := l.get(timedAt)
	if err := database.GetDB().Model(&model.FileShare{}).Where("id = ?", timed.Id).Update("expires_at", time.Now().Unix()-1).Error; err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{timedAt, hrefIn(page)} {
		if code, _ := l.get(at); code != http.StatusNotFound {
			t.Errorf("%s still works after its time: %d", at, code)
		}
	}
	host, _, err := l.files.On("direct")
	if err != nil {
		t.Fatal(err)
	}
	_, movedAt := l.share("old.txt", "x", service.FileShareRequest{})
	change := func(op files.Op) {
		t.Helper()
		if job, err := host.Change(ctx, op); err != nil || job.State != files.JobDone {
			t.Fatalf("%s = %+v (%v)", op.Kind, job, err)
		}
	}
	change(files.Op{Kind: files.OpRename, Paths: []string{filepath.Join(l.home, "old.txt")}, Name: "new.txt"})
	if _, page := l.get(movedAt); !strings.Contains(page, "new.txt") {
		t.Errorf("the link lost its renamed file: %s", page)
	}
	change(files.Op{Kind: files.OpDelete, Paths: []string{filepath.Join(l.home, "new.txt")}})
	if code, _ := l.get(movedAt); code != http.StatusNotFound {
		t.Errorf("the link of a deleted file = %d", code)
	}
	stopped, stoppedAt := l.share("s.txt", "x", service.FileShareRequest{})
	if _, err := l.shares.Stop(ctx, stopped.Id); err != nil {
		t.Fatal(err)
	}
	if code, _ := l.get(stoppedAt); code != http.StatusNotFound {
		t.Errorf("a stopped link = %d", code)
	}
}
