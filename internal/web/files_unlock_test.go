package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/crypto"
	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
)

// A stolen browser session alone must not be enough to change the system's folders.
func TestSystemFoldersOpenOnlyWithThePanelPassword(t *testing.T) {
	t.Setenv("XUI_FILES_FOLDER", filepath.Join(t.TempDir(), "files"))
	node := startContractNode(t)
	base := node.srv.URL
	// The lockout outlives this test and counts per name, so no other test may use this one.
	user := "files-" + random.Seq(8)
	hashed, err := crypto.HashPasswordAsBcrypt("browser-pass")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&model.User{}).Where("id > 0").Updates(map[string]any{"username": user, "password": hashed}).Error; err != nil {
		t.Fatal(err)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar}
	type reply struct {
		Success bool
		Msg     string
		Obj     json.RawMessage
	}
	do := func(method, path string, body any) reply {
		t.Helper()
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequestWithContext(t.Context(), method, base+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if method != http.MethodGet {
			got, err := browser.Get(base + "/csrf-token")
			if err != nil {
				t.Fatal(err)
			}
			var token struct{ Obj string }
			_ = json.NewDecoder(got.Body).Decode(&token)
			got.Body.Close()
			req.Header.Set("X-CSRF-Token", token.Obj)
		}
		resp, err := browser.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out reply
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("%s: status %d: %v", path, resp.StatusCode, err)
		}
		return out
	}
	open := func() int {
		t.Helper()
		var listing struct{ UnlockedFor int }
		got := do(http.MethodGet, "/panel/api/files/list?server=direct&path="+url.QueryEscape("/"), nil)
		if err := json.Unmarshal(got.Obj, &listing); err != nil {
			t.Fatalf("list: %v (%s)", err, got.Msg)
		}
		return listing.UnlockedFor
	}

	if got := do(http.MethodPost, "/login", map[string]string{"username": user, "password": "browser-pass"}); !got.Success {
		t.Fatalf("login: %s", got.Msg)
	}
	unlock := func(password string) reply {
		return do(http.MethodPost, "/panel/api/files/unlock", map[string]string{"server": "direct", "password": password})
	}
	if got := unlock("guess"); got.Success || got.Msg != "that is not the panel password" {
		t.Fatalf("wrong password answered %+v", got)
	}
	if left := open(); left != 0 {
		t.Fatalf("a wrong password opened the folders for %d s", left)
	}
	if got := unlock("browser-pass"); !got.Success {
		t.Fatalf("right password: %s", got.Msg)
	}
	if left := open(); left < 890 || left > 900 {
		t.Fatalf("open for %d s, want 15 minutes", left)
	}
	if got := do(http.MethodPost, "/panel/api/files/lock", map[string]string{"server": "direct"}); !got.Success {
		t.Fatalf("lock: %s", got.Msg)
	}
	if left := open(); left != 0 {
		t.Fatalf("still open for %d s after locking", left)
	}
	for range 6 {
		unlock("guess")
	}
	if got := unlock("browser-pass"); got.Success || got.Msg != "too many wrong passwords; try again later" {
		t.Fatalf("after many wrong passwords the right one answered %+v", got)
	}
}
