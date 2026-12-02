package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/linktest"
)

type fakeLinkTest struct {
	state       linktest.LinkTestState
	err         error
	calls       []string
	testLink    string
	testMethods []string
}

func (f *fakeLinkTest) State() linktest.LinkTestState { return f.state }
func (f *fakeLinkTest) StartResponder(host string) error {
	f.calls = append(f.calls, "responder:"+host)
	return f.err
}
func (f *fakeLinkTest) StopResponder() { f.calls = append(f.calls, "stop-responder") }
func (f *fakeLinkTest) StartTest(link string, methods []string) error {
	f.calls, f.testLink, f.testMethods = append(f.calls, "test"), link, methods
	return f.err
}
func (f *fakeLinkTest) StopTest() { f.calls = append(f.calls, "stop-test") }

func linkTestRequest(t *testing.T, f *fakeLinkTest, method, path, body string) map[string]any {
	t.Helper()
	a := &TunnelController{linkTest: f}
	engine := gin.New()
	engine.GET("/linktest", a.linkTestState)
	engine.POST("/linktest/responder/start", a.linkTestResponderStart)
	engine.POST("/linktest/responder/stop", a.linkTestResponderStop)
	engine.POST("/linktest/run", a.linkTestRun)
	engine.POST("/linktest/stop", a.linkTestStop)
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	var env map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode %s: %v", w.Body.String(), err)
	}
	return env
}

func TestLinkTestStateUsesTheKeysThePageReads(t *testing.T) {
	f := &fakeLinkTest{state: linktest.LinkTestState{
		Installed: true,
		Responder: linktest.LinkTestResponder{Active: true, Link: "ctunnel-test://abc", Host: "203.0.113.10"},
		Test:      linktest.LinkTestRun{Status: linktest.StatusDone, Output: "CONNECTION TEST"},
	}}
	obj, _ := linkTestRequest(t, f, http.MethodGet, "/linktest", "")["obj"].(map[string]any)
	responder, _ := obj["responder"].(map[string]any)
	test, _ := obj["test"].(map[string]any)
	if obj["installed"] != true || responder["active"] != true || responder["link"] != "ctunnel-test://abc" ||
		test["status"] != "done" || test["output"] != "CONNECTION TEST" {
		t.Fatalf("state obj = %v", obj)
	}
}

func TestStartingTheResponderPassesTheHostAndAnswersWithTheState(t *testing.T) {
	f := &fakeLinkTest{state: linktest.LinkTestState{Responder: linktest.LinkTestResponder{Active: true, Link: "ctunnel-test://abc"}}}
	env := linkTestRequest(t, f, http.MethodPost, "/linktest/responder/start", `{"host":"203.0.113.10"}`)
	obj, _ := env["obj"].(map[string]any)
	responder, _ := obj["responder"].(map[string]any)
	if env["success"] != true || responder["link"] != "ctunnel-test://abc" || len(f.calls) != 1 || f.calls[0] != "responder:203.0.113.10" {
		t.Fatalf("envelope = %v, calls = %v", env, f.calls)
	}
}

func TestTheLinkTestReportsWhyItCouldNotStart(t *testing.T) {
	f := &fakeLinkTest{err: errors.New("the C-Tunnel tool is not installed on this server")}
	for _, path := range []string{"/linktest/responder/start", "/linktest/run"} {
		env := linkTestRequest(t, f, http.MethodPost, path, `{"host":"203.0.113.10","link":"ctunnel-test://abc"}`)
		if env["success"] != false || !strings.Contains(env["msg"].(string), "not installed") {
			t.Errorf("%s: envelope = %v, want a failure saying the tool is not installed", path, env)
		}
	}
	f = &fakeLinkTest{}
	if env := linkTestRequest(t, f, http.MethodPost, "/linktest/run", `{"link":`); env["success"] != false || len(f.calls) != 0 {
		t.Errorf("a body that is not JSON: envelope = %v, calls = %v, want a refusal that starts nothing", env, f.calls)
	}
}

func TestRunningTheTestPassesTheLinkAndTheMethods(t *testing.T) {
	f := &fakeLinkTest{}
	env := linkTestRequest(t, f, http.MethodPost, "/linktest/run", `{"link":"ctunnel-test://abc","methods":["tcp","wss"]}`)
	if env["success"] != true || f.testLink != "ctunnel-test://abc" || strings.Join(f.testMethods, ",") != "tcp,wss" {
		t.Fatalf("envelope = %v, link = %q, methods = %v", env, f.testLink, f.testMethods)
	}
}

func TestTheStopRoutesStopTheirOwnJobOnly(t *testing.T) {
	f := &fakeLinkTest{}
	linkTestRequest(t, f, http.MethodPost, "/linktest/responder/stop", "")
	linkTestRequest(t, f, http.MethodPost, "/linktest/stop", "")
	if got := strings.Join(f.calls, ","); got != "stop-responder,stop-test" {
		t.Fatalf("calls = %s, want the responder stopped by its route and the test by its own", got)
	}
}
