package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type fakeJoiner struct {
	err   error
	links []string
}

func (f *fakeJoiner) Join(_ context.Context, link string) error {
	f.links = append(f.links, link)
	return f.err
}

func joinRequest(t *testing.T, f *fakeJoiner, body string) map[string]any {
	t.Helper()
	a := &EnrolmentController{joiner: f}
	engine := gin.New()
	engine.POST("/join", a.join)
	req := httptest.NewRequest(http.MethodPost, "/join", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	var env map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode %s: %v", w.Body.String(), err)
	}
	return env
}

func TestJoiningAcceptsTheWholeCommandAndPassesOnlyTheLink(t *testing.T) {
	f := &fakeJoiner{}
	env := joinRequest(t, f, `{"link":"dalan enrol 'dalan://enrol/abc_-1'\n"}`)
	if env["success"] != true || len(f.links) != 1 || f.links[0] != "dalan://enrol/abc_-1" {
		t.Fatalf("envelope = %v, joined with %v; want success and the bare link", env, f.links)
	}
}

func TestJoiningRefusesTextWithoutALinkAndJoinsNothing(t *testing.T) {
	f := &fakeJoiner{}
	for _, body := range []string{`{"link":"dalan enrol"}`, `{"link":""}`, `{"link":`} {
		env := joinRequest(t, f, body)
		if env["success"] != false {
			t.Errorf("body %s: envelope = %v, want a refusal", body, env)
		}
	}
	if len(f.links) != 0 {
		t.Fatalf("joined with %v, want no attempt", f.links)
	}
}

func TestJoiningShowsWhyTheMainPanelRefused(t *testing.T) {
	f := &fakeJoiner{err: errors.New("this enrolment link is not valid: it was used, cancelled or has expired")}
	env := joinRequest(t, f, `{"link":"dalan://enrol/abc"}`)
	if env["success"] != false || !strings.Contains(env["msg"].(string), "has expired") {
		t.Fatalf("envelope = %v, want a failure carrying the reason", env)
	}
}
