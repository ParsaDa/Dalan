package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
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
	testMethods []linktest.LinkTestMethod
	testSpeed   bool
}

func (f *fakeLinkTest) State() linktest.LinkTestState { return f.state }
func (f *fakeLinkTest) StartResponder(engine, host string, port int) error {
	f.calls = append(f.calls, fmt.Sprintf("responder:%s:%s:%d", engine, host, port))
	return f.err
}
func (f *fakeLinkTest) StopResponder() { f.calls = append(f.calls, "stop-responder") }
func (f *fakeLinkTest) StartTest(link string, methods []linktest.LinkTestMethod, speed bool) error {
	f.calls, f.testLink, f.testMethods, f.testSpeed = append(f.calls, "test"), link, methods, speed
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
		Engines:   []linktest.LinkTestEngine{{ID: "rakhsh", Installed: true}},
		Responder: linktest.LinkTestResponder{Active: true, Link: "dalan-test://abc", Host: "203.0.113.10"},
		Test:      linktest.LinkTestRun{Status: linktest.StatusDone, Rows: []linktest.LinkTestRow{{Method: "wss", LossPct: -1}}},
	}}
	obj, _ := linkTestRequest(t, f, http.MethodGet, "/linktest", "")["obj"].(map[string]any)
	responder, _ := obj["responder"].(map[string]any)
	test, _ := obj["test"].(map[string]any)
	engines, _ := obj["engines"].([]any)
	rows, _ := test["rows"].([]any)
	if len(engines) != 1 || engines[0].(map[string]any)["installed"] != true || responder["active"] != true || responder["link"] != "dalan-test://abc" ||
		test["status"] != "done" || len(rows) != 1 || rows[0].(map[string]any)["lossPct"] != -1.0 {
		t.Fatalf("state obj = %v", obj)
	}
}

func TestStartingTheResponderPassesTheHostAndAnswersWithTheState(t *testing.T) {
	f := &fakeLinkTest{state: linktest.LinkTestState{Responder: linktest.LinkTestResponder{Active: true, Link: "dalan-test://abc"}}}
	env := linkTestRequest(t, f, http.MethodPost, "/linktest/responder/start", `{"engine":"rakhsh","host":"203.0.113.10","port":7800}`)
	obj, _ := env["obj"].(map[string]any)
	responder, _ := obj["responder"].(map[string]any)
	if env["success"] != true || responder["link"] != "dalan-test://abc" || len(f.calls) != 1 || f.calls[0] != "responder:rakhsh:203.0.113.10:7800" {
		t.Fatalf("envelope = %v, calls = %v", env, f.calls)
	}
}

func TestTheLinkTestReportsWhyItCouldNotStart(t *testing.T) {
	f := &fakeLinkTest{err: errors.New("C-Tunnel is not installed on this server")}
	for _, path := range []string{"/linktest/responder/start", "/linktest/run"} {
		env := linkTestRequest(t, f, http.MethodPost, path, `{"host":"203.0.113.10","link":"dalan-test://abc"}`)
		if env["success"] != false || !strings.Contains(env["msg"].(string), "not installed") {
			t.Errorf("%s: envelope = %v, want a failure saying the tool is not installed", path, env)
		}
	}
	f = &fakeLinkTest{}
	if env := linkTestRequest(t, f, http.MethodPost, "/linktest/run", `{"link":`); env["success"] != false || len(f.calls) != 0 {
		t.Errorf("a body that is not JSON: envelope = %v, calls = %v, want a refusal that starts nothing", env, f.calls)
	}
}

func TestRunningTheTestPassesTheLinkTheMethodsAndTheSpeedChoice(t *testing.T) {
	const body = `{"link":"dalan-test://abc","methods":[{"mode":"direct","method":"wss"}]`
	for sent, speed := range map[string]bool{body + "}": true, body + `,"speed":false}`: false} {
		f := &fakeLinkTest{}
		env := linkTestRequest(t, f, http.MethodPost, "/linktest/run", sent)
		want := []linktest.LinkTestMethod{{Mode: "direct", Method: "wss"}}
		if env["success"] != true || f.testLink != "dalan-test://abc" || !slices.Equal(f.testMethods, want) || f.testSpeed != speed {
			t.Errorf("%s: envelope = %v, link = %q, methods = %v, speed = %v", sent, env, f.testLink, f.testMethods, f.testSpeed)
		}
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
