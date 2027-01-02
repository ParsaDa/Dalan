package runtime

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestTheAddressOfANodeLeavesOutThePortItsSchemeImplies(t *testing.T) {
	for want, n := range map[string]model.Node{
		"https://node.example.com/":      {Scheme: "https", Address: "node.example.com", Port: 443},
		"http://node.example.com/":       {Scheme: "http", Address: "node.example.com", Port: 80},
		"https://[2001:db8::1]/":         {Scheme: "https", Address: "2001:db8::1", Port: 443},
		"https://[2001:db8::1]:2053/":    {Scheme: "https", Address: "2001:db8::1", Port: 2053},
		"http://node.example.com:443/":   {Scheme: "http", Address: "node.example.com", Port: 443},
		"https://node.example.com:2053/": {Scheme: "https", Address: "node.example.com", Port: 2053},
	} {
		got, err := NewRemote(&n, nil).baseURL()
		if err != nil || got != want {
			t.Errorf("baseURL = %q, %v; want %q", got, err, want)
		}
	}
}

type switchingEgress struct{ url string }

func (s *switchingEgress) NodeEgressProxyURL(int) string { return s.url }

func TestANodeCalledBeforeItsWayOutWasReadyUsesItAfterwards(t *testing.T) {
	proxied := 0
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxied++
		fmt.Fprint(w, `{"success":true,"obj":[]}`)
	}))
	defer proxy.Close()
	direct := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		direct++
		fmt.Fprint(w, `{"success":true,"obj":[]}`)
	}))
	defer srv.Close()

	n := nodeForPlainServer(t, srv, "verify", "tok")
	n.OutboundTag = "grday0"
	egress := &switchingEgress{}
	r := NewRemote(n, egress)
	for _, url := range []string{"", proxy.URL} {
		egress.url = url
		if _, err := r.ListInboundOptions(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if direct != 1 || proxied != 1 {
		t.Fatalf("direct = %d, through the chosen way = %d; want one each", direct, proxied)
	}
}

func TestAWebPageInsteadOfTheNodesAnswerIsSaidInOneLine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, "<!DOCTYPE html><html><body>Service down</body></html>")
	}))
	defer srv.Close()
	_, err := NewRemote(nodeForPlainServer(t, srv, "verify", "tok"), nil).ListTunnels(context.Background())
	want := "the node's panel did not answer: a web server in front of it sent HTTP 503 Service Unavailable (GET panel/api/tunnels/list)"
	if err == nil || err.Error() != want {
		t.Fatalf("error = %v\nwant    %s", err, want)
	}
}
