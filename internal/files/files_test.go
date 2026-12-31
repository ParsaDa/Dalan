package files

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// lab is a store on a small server of its own: srv is its home, etc a system folder, panel the panel's data.
type lab struct {
	*Store
	root string
	at   time.Time
}

func newLab(t *testing.T) *lab {
	t.Helper()
	root, err := os.MkdirTemp(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	root = real(root)
	l := &lab{root: root, at: time.Unix(1798700000, 0)}
	old := systemFolders
	systemFolders = []string{root + "/etc"}
	t.Cleanup(func() { systemFolders = old })
	for _, dir := range []string{"etc", "var"} {
		if err := os.Mkdir(path.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	l.write(t, "etc/hosts", "127.0.0.1 localhost")
	l.write(t, "panel/x-ui.db", "secret")
	l.Store, err = New(Options{Home: root + "/srv", PanelData: []string{root + "/panel"}, Secrets: []string{root + "/etc/key"}})
	if err != nil {
		t.Fatal(err)
	}
	l.now = func() time.Time { return l.at }
	return l
}

func (l *lab) p(rel string) string { return path.Join(l.root, rel) }

func (l *lab) write(t *testing.T, rel, text string) {
	t.Helper()
	if err := os.MkdirAll(path.Dir(l.p(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.p(rel), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (l *lab) read(t *testing.T, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(l.p(rel))
	if err != nil {
		return "missing"
	}
	return string(raw)
}

func (l *lab) names(t *testing.T, rel string) string {
	t.Helper()
	list, err := l.List(l.p(rel))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range list.Entries {
		out = append(out, e.Name)
	}
	return strings.Join(out, " ")
}

func (l *lab) apply(t *testing.T, op Op) FileResult {
	t.Helper()
	res, err := l.Apply(context.Background(), op, nil)
	if err != nil {
		t.Fatalf("%s: %v", op.Kind, err)
	}
	return res
}

func TestRulesOfWhatMayChange(t *testing.T) {
	l := newLab(t)
	l.write(t, "srv/a.txt", "a")
	l.write(t, "var/b.txt", "b")
	if err := os.Symlink(l.p("etc"), l.p("srv/way-in")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(l.p("etc/hosts"), l.p("srv/hosts")); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		op       Op
		locked   error
		unlocked error
	}{
		{"new folder in a system folder", Op{Kind: OpFolder, To: l.p("etc"), Name: "x"}, ErrLocked, nil},
		{"the same through a link", Op{Kind: OpFolder, To: l.p("srv/way-in"), Name: "y"}, ErrLocked, nil},
		{"text of a system file through a link", Op{Kind: OpText, Paths: []string{l.p("srv/hosts")}, Text: "x"}, ErrLocked, nil},
		{"delete a system file", Op{Kind: OpDelete, Paths: []string{l.p("etc/hosts")}}, ErrLocked, nil},
		{"delete a system folder", Op{Kind: OpDelete, Paths: []string{l.p("etc")}}, ErrNeeded, ErrNeeded},
		{"rename My files", Op{Kind: OpRename, Paths: []string{l.p("srv")}, Name: "z"}, ErrNeeded, ErrNeeded},
		{"move the folder around the home", Op{Kind: OpMove, Paths: []string{l.root}, To: l.p("var")}, ErrNeeded, ErrNeeded},
		{"copy into the panel's data", Op{Kind: OpCopy, Paths: []string{l.p("srv/a.txt")}, To: l.p("panel")}, ErrPanelOwn, ErrPanelOwn},
		{"delete the panel's database", Op{Kind: OpDelete, Paths: []string{l.p("panel/x-ui.db")}}, ErrPanelOwn, ErrPanelOwn},
		{"reach the store's own folder", Op{Kind: OpDelete, Paths: []string{l.p("srv/.dalan/trash")}}, ErrNotFound, ErrNotFound},
		{"a name that leaves the folder", Op{Kind: OpRename, Paths: []string{l.p("srv/a.txt")}, Name: "../a"}, ErrBadName, ErrBadName},
		{"a name in use", Op{Kind: OpRename, Paths: []string{l.p("srv/a.txt")}, Name: "hosts"}, ErrNameTaken, ErrNameTaken},
	}
	for _, c := range cases {
		if _, err := l.Apply(context.Background(), c.op, nil); err == nil || err.Error() != c.locked.Error() {
			t.Errorf("%s = %v, want %v", c.name, err, c.locked)
		}
	}
	l.Unlock()
	for _, c := range cases {
		_, err := l.Apply(context.Background(), c.op, nil)
		if (c.unlocked == nil) != (err == nil) || (err != nil && err.Error() != c.unlocked.Error()) {
			t.Errorf("%s, unlocked = %v, want %v", c.name, err, c.unlocked)
		}
	}
	l.at = l.at.Add(UnlockFor)
	if _, err := l.Apply(context.Background(), Op{Kind: OpFolder, To: l.p("etc"), Name: "late"}, nil); err == nil || err.Error() != ErrLocked.Error() {
		t.Errorf("after 15 minutes = %v, want it locked again", err)
	}
}

func TestSecretsAreNeverShared(t *testing.T) {
	l := newLab(t)
	l.write(t, "srv/ok.txt", "ok")
	l.write(t, "etc/key", "k")
	l.write(t, "var/me/.ssh/id_ed25519", "k")
	if err := os.Symlink(l.p("panel/x-ui.db"), l.p("srv/innocent.pdf")); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]error{
		"srv/ok.txt": nil, "srv": nil, "etc/hosts": nil,
		"panel/x-ui.db": ErrSecret, "panel": ErrSecret, "etc/key": ErrSecret, "etc": ErrSecret,
		"srv/innocent.pdf": ErrSecret, "var/me/.ssh/id_ed25519": ErrSecret, "srv/.dalan/trash": ErrSecret,
	} {
		if err := l.MayShare(l.p(rel)); !errors.Is(err, want) {
			t.Errorf("MayShare(%s) = %v, want %v", rel, err, want)
		}
	}
	// A folder that is fine by itself leaves out what is not.
	raw := l.zipped(t, true, l.p("var"))
	if len(raw) != 0 {
		t.Errorf("a shared folder gave away %v", raw)
	}
}

func (l *lab) zipped(t *testing.T, share bool, paths ...string) map[string]string {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := l.Send(rec, httptest.NewRequest(http.MethodGet, "/", nil), Take{Paths: paths, Share: share}); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(r)
		out[f.Name] = string(raw)
	}
	return out
}

func TestChanges(t *testing.T) {
	l := newLab(t)
	l.write(t, "srv/docs/guide.txt", "one")
	l.write(t, "srv/guide.txt", "two")
	guide := l.p("srv/guide.txt")

	l.apply(t, Op{Kind: OpCopy, Paths: []string{guide}, To: l.p("srv/docs")})
	if got := l.names(t, "srv/docs"); got != "guide (2).txt guide.txt" || l.read(t, "srv/docs/guide.txt") != "one" {
		t.Fatalf("after the copy docs holds %q", got)
	}
	if _, err := l.Apply(context.Background(), Op{Kind: OpCopy, Paths: []string{l.p("srv/docs")}, To: l.p("srv/docs")}, nil); err == nil || err.Error() != "a folder can't be put inside itself" {
		t.Errorf("a folder into itself = %v", err)
	}
	res := l.apply(t, Op{Kind: OpMove, Paths: []string{guide}, To: l.p("var")})
	if !slices.Equal(res.Moved, []FileMove{{guide, l.p("var/guide.txt")}}) || l.read(t, "var/guide.txt") != "two" || l.read(t, "srv/guide.txt") != "missing" {
		t.Fatalf("move = %+v", res)
	}
	l.apply(t, Op{Kind: OpMode, Paths: []string{l.p("var/guide.txt")}, Mode: "600"})
	if e, err := l.Stat(l.p("var/guide.txt"), false); err != nil || e.Mode != "600" {
		t.Errorf("mode = %+v (%v)", e, err)
	}
	text, err := l.ReadText(l.p("var/guide.txt"))
	if err != nil || text.Text != "two" {
		t.Fatalf("ReadText = %+v (%v)", text, err)
	}
	if _, err := l.Apply(context.Background(), Op{Kind: OpText, Paths: []string{l.p("var/guide.txt")}, Text: "x", ModTime: text.ModTime - 5}, nil); err == nil || err.Error() != "this file was changed meanwhile; open it again" {
		t.Errorf("saving over a newer file = %v", err)
	}
	l.apply(t, Op{Kind: OpText, Paths: []string{l.p("var/guide.txt")}, Text: "three", ModTime: text.ModTime})
	if got := l.read(t, "var/guide.txt"); got != "three" {
		t.Errorf("saved text = %q", got)
	}
}

func TestTrashPutsBackAndEmptiesItself(t *testing.T) {
	l := newLab(t)
	l.write(t, "srv/docs/a.txt", "a")
	l.write(t, "srv/b.txt", "b")
	l.apply(t, Op{Kind: OpDelete, Paths: []string{l.p("srv/docs"), l.p("srv/b.txt")}})
	if got := l.names(t, "srv"); got != "" {
		t.Fatalf("still listed: %q", got)
	}
	list, err := l.Trash()
	if err != nil || len(list) != 2 {
		t.Fatalf("Trash = %+v (%v)", list, err)
	}
	ids := map[string]string{}
	for _, x := range list {
		ids[x.Name] = x.Id
	}
	l.write(t, "srv/b.txt", "newer")
	l.apply(t, Op{Kind: OpRestore, Paths: []string{ids["docs"], ids["b.txt"]}})
	if l.read(t, "srv/docs/a.txt") != "a" || l.read(t, "srv/b (2).txt") != "b" || l.read(t, "srv/b.txt") != "newer" {
		t.Fatalf("put back wrong: %q", l.names(t, "srv"))
	}
	l.apply(t, Op{Kind: OpDelete, Paths: []string{l.p("srv/b.txt")}})
	l.at = l.at.Add(TrashFor - time.Second)
	l.Clean()
	if list, _ := l.Trash(); len(list) != 1 {
		t.Fatalf("emptied before 30 days: %+v", list)
	}
	l.at = l.at.Add(time.Second)
	l.Clean()
	if list, _ := l.Trash(); len(list) != 0 {
		t.Fatalf("still there after 30 days: %+v", list)
	}
}

func TestZipThereAndBack(t *testing.T) {
	l := newLab(t)
	l.write(t, "srv/pack/in/a.txt", "a")
	l.write(t, "srv/pack/b.txt", "b")
	l.write(t, "srv/c.txt", "c")
	got := l.zipped(t, false, l.p("srv/pack"), l.p("srv/c.txt"))
	if len(got) != 3 || got["pack/in/a.txt"] != "a" || got["pack/b.txt"] != "b" || got["c.txt"] != "c" {
		t.Fatalf("zip = %v", got)
	}

	f, err := os.Create(l.p("srv/evil.zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, text := range map[string]string{"../../var/out.txt": "out", "sub/in.txt": "in"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(text))
	}
	link := &zip.FileHeader{Name: "link"}
	link.SetMode(os.ModeSymlink | 0o777)
	w, err := z.CreateHeader(link)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("/etc/passwd"))
	if err := errors.Join(z.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	res := l.apply(t, Op{Kind: OpUnzip, Paths: []string{l.p("srv/evil.zip")}})
	if res.Made[0] != l.p("srv/evil") || l.read(t, "srv/evil/sub/in.txt") != "in" || l.read(t, "var/out.txt") != "missing" || l.read(t, "srv/evil/var/out.txt") != "out" {
		t.Fatalf("unzip = %+v", res)
	}
	if got := l.names(t, "srv/evil"); got != "sub var" {
		t.Errorf("a link came out of the zip: %q", got)
	}
}

func TestUploadGoesOnAfterABreak(t *testing.T) {
	l := newLab(t)
	l.write(t, "srv/film.mp4", "old")
	plan := UploadPlan{Dir: l.p("srv"), Name: "film.mp4", Size: 10, Modified: 7}
	up, err := l.StartUpload(plan)
	if err != nil {
		t.Fatal(err)
	}
	if up, err = l.Append(up.Id, 0, []byte("hello")); err != nil || up.Received != 5 {
		t.Fatalf("first part = %+v (%v)", up, err)
	}
	// The answer got lost: the browser sends the same part again.
	if up, err = l.Append(up.Id, 0, []byte("hello")); err != nil || up.Received != 5 {
		t.Fatalf("part sent twice = %+v (%v)", up, err)
	}
	if _, err := l.FinishUpload(up.Id); err == nil || err.Error() != "only 5 of 10 bytes have arrived" {
		t.Fatalf("finishing half a file = %v", err)
	}
	again, err := l.StartUpload(plan)
	if err != nil || again.Id != up.Id || again.Received != 5 {
		t.Fatalf("taken up again = %+v (%v)", again, err)
	}
	if _, err := l.Append(up.Id, 5, []byte("world and more")); err == nil {
		t.Fatal("more bytes than the file has were taken")
	}
	if up, err = l.Append(up.Id, 5, []byte("world")); err != nil || up.Received != 10 {
		t.Fatalf("last part = %+v (%v)", up, err)
	}
	job, err := l.FinishUpload(up.Id)
	if err != nil || job.State != JobDone {
		t.Fatalf("finish = %+v (%v)", job, err)
	}
	e, err := l.Stat(job.Result.Made[0], false)
	if err != nil || e.Name != "film (2).mp4" || e.Mode != "644" || l.read(t, "srv/film (2).mp4") != "helloworld" {
		t.Fatalf("finished = %+v (%v)", e, err)
	}
	if _, err := l.StartUpload(UploadPlan{Dir: l.p("etc"), Name: "x", Size: 1}); err == nil || err.Error() != ErrLocked.Error() {
		t.Errorf("upload into a locked folder = %v", err)
	}
	if _, err := l.Append("../../../../etc/hosts", 0, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("an id that is a path = %v", err)
	}
}

func TestReadOnlyFolderGoesThroughTheHelper(t *testing.T) {
	l := newLab(t)
	var asked []Op
	l.helper = func(op Op, unlocked bool) (FileResult, error) {
		if !unlocked {
			t.Error("the helper was not told that the folders are open")
		}
		asked = append(asked, op)
		return FileResult{Made: []string{"by helper"}}, nil
	}
	l.Unlock()
	res, err := l.step(context.Background(), Op{Kind: OpFolder, To: "/proc/sys", Name: "x"}, nil)
	if err == nil || len(asked) != 0 {
		t.Fatalf("a rule of the store was sent to the helper: %v %v", res, err)
	}
	// /sys stands in for a folder the sandbox made read-only.
	old := kernelFolders
	kernelFolders = nil
	defer func() { kernelFolders = old }()
	if err := os.Mkdir("/sys/dalan-test", 0o755); !errors.Is(err, syscall.EROFS) && !errors.Is(err, os.ErrPermission) {
		t.Skipf("/sys is not read-only here: %v", err)
	}
	res, err = l.step(context.Background(), Op{Kind: OpFolder, To: "/sys", Name: "dalan-test"}, nil)
	if err != nil || len(asked) != 1 || res.Made[0] != "by helper" {
		t.Fatalf("step = %+v (%v), helper asked %d times", res, err, len(asked))
	}
}

func TestHelperKeepsTheRules(t *testing.T) {
	l := newLab(t)
	ask := func(unlocked bool, op Op) string {
		t.Helper()
		in, out := new(bytes.Buffer), new(bytes.Buffer)
		mustEncode(t, in, helperJob{Options: l.opt, Op: op, Unlocked: unlocked})
		if err := RunHelper(in, out); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out.String())
	}
	op := Op{Kind: OpFolder, To: l.p("etc"), Name: "nginx"}
	if got := ask(false, op); !strings.Contains(got, ErrLocked.Error()) {
		t.Errorf("locked = %s", got)
	}
	if got := ask(true, op); !strings.Contains(got, `"error":""`) || l.names(t, "etc") != "hosts nginx" {
		t.Errorf("unlocked = %s, etc holds %q", got, l.names(t, "etc"))
	}
	if got := ask(true, Op{Kind: OpDelete, Paths: []string{l.p("panel/x-ui.db")}}); !strings.Contains(got, ErrPanelOwn.Error()) {
		t.Errorf("deleting the database = %s", got)
	}
}

func TestDownload(t *testing.T) {
	l := newLab(t)
	l.write(t, "srv/page.html", "<script>alert(1)</script>")
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Range", "bytes=8-")
	w := httptest.NewRecorder()
	if err := l.Send(w, r, Take{Paths: []string{l.p("srv/page.html")}, Share: false}); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusPartialContent || w.Body.String() != "alert(1)</script>" {
		t.Errorf("resumed download = %d %q", w.Code, w.Body)
	}
	h := w.Header()
	if h.Get("Content-Type") != "application/octet-stream" || h.Get("Content-Disposition") != "attachment; filename=page.html" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("a page could run in the browser: %v", h)
	}
	if err := l.Send(httptest.NewRecorder(), r, Take{Paths: []string{"/dev/null"}, Share: false}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a device = %v", err)
	}
	if err := syscall.Mkfifo(l.p("srv/pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Send(httptest.NewRecorder(), r, Take{Paths: []string{l.p("srv/pipe")}, Share: false}); !errors.Is(err, ErrNotFile) {
		t.Errorf("a pipe = %v", err)
	}
}

func TestFetch(t *testing.T) {
	l := newLab(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="../../geo.dat"`)
		_, _ = w.Write([]byte("geo"))
	}))
	defer site.Close()
	if _, err := l.Apply(context.Background(), Op{Kind: OpFetch, To: l.p("srv"), URL: site.URL}, nil); err == nil || !strings.Contains(err.Error(), "private") {
		t.Fatalf("a link into the server itself = %v", err)
	}
	old := fetchClient
	fetchClient = site.Client()
	defer func() { fetchClient = old }()
	if _, err := l.Apply(context.Background(), Op{Kind: OpFetch, To: l.p("srv"), URL: site.URL + "/gone"}, nil); err == nil || err.Error() != "the link answered 404 Not Found" {
		t.Errorf("a dead link = %v", err)
	}
	l.apply(t, Op{Kind: OpFetch, To: l.p("srv"), URL: site.URL + "/x"})
	if l.read(t, "srv/geo.dat") != "geo" || l.names(t, "srv") != "geo.dat" {
		t.Errorf("fetched into %q", l.names(t, "srv"))
	}
}

func TestSpaceAndKinds(t *testing.T) {
	l := newLab(t)
	l.write(t, "srv/a.mp4", "12345")
	l.write(t, "srv/deep/b.MKV", "123")
	l.write(t, "srv/c.pdf", "1")
	l.write(t, "srv/.dalan/trash/x/item", "1234567")
	space, err := l.Space()
	if err != nil || len(space.Kinds) != 3 || space.Kinds[0] != (FileSpaceKind{KindVideo, 8}) || space.Kinds[1] != (FileSpaceKind{KindDocuments, 1}) || space.Kinds[2].Kind != KindSystem {
		t.Fatalf("Space = %+v (%v)", space, err)
	}
	found, err := l.Find(KindVideo)
	if err != nil || len(found) != 2 {
		t.Fatalf("Find = %+v (%v)", found, err)
	}
}

// Red on the left half and blue on the right, stored turned the way a phone held upright stores it.
func TestThumbStandsUpright(t *testing.T) {
	l := newLab(t)
	stored := image.NewRGBA(image.Rect(0, 0, 40, 80))
	for y := range 80 {
		for x := range 40 {
			// Orientation 6: the top of the stored picture is the right side of the photo.
			c := color.RGBA{0, 0, 255, 255}
			if y >= 40 {
				c = color.RGBA{255, 0, 0, 255}
			}
			stored.SetRGBA(x, y, c)
		}
	}
	var plainJPEG bytes.Buffer
	if err := jpeg.Encode(&plainJPEG, stored, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	tiff := []byte("MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00")
	exif := append([]byte("Exif\x00\x00"), tiff...)
	raw := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	raw = append(raw, plainJPEG.Bytes()[2:]...)
	l.write(t, "srv/photo.jpg", string(raw))
	w := httptest.NewRecorder()
	if err := l.Thumb(w, httptest.NewRequest(http.MethodGet, "/", nil), l.p("srv/photo.jpg")); err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 80 || b.Dy() != 40 {
		t.Fatalf("size = %v, want it lying down", b)
	}
	lr, _, lb, _ := img.At(10, 20).RGBA()
	rr, _, rb, _ := img.At(70, 20).RGBA()
	if lr < lb || rb < rr {
		t.Errorf("left is %d/%d and right %d/%d, want red then blue", lr>>8, lb>>8, rr>>8, rb>>8)
	}
	l.write(t, "srv/not.png", "hello")
	if err := l.Thumb(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), l.p("srv/not.png")); !errors.Is(err, errNoThumb) {
		t.Errorf("a text called png = %v", err)
	}
}

func mustEncode(t *testing.T, w io.Writer, v any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Fatal(err)
	}
}
