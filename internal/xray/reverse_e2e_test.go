package xray

import (
	"slices"
	"testing"
	"time"
)

// A reverse tunnel's tag is an outbound of the core only while the other server is connected, which is how
// the panel shows whether the tunnel is up.
func TestE2EReverseTagIsAnOutboundWhileTheOtherServerIsConnected(t *testing.T) {
	const id = "8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e10"
	port := freePort(t)
	portal := startE2ECore(t, []any{map[string]any{
		"listen": "127.0.0.1", "port": port, "protocol": "vless", "tag": "in",
		"settings": map[string]any{
			"decryption": "none",
			"clients":    []any{map[string]any{"id": id, "email": "ir", "reverse": map[string]any{"tag": "rev-ir"}}},
		},
	}})
	connected := func() bool {
		tags, err := portal.api.OutboundTags()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(tags, "direct") {
			t.Fatalf("outbound tags = %v, want the config's own outbounds among them", tags)
		}
		return slices.Contains(tags, "rev-ir")
	}
	if connected() {
		t.Fatal("the reverse tag is listed before anything connected")
	}
	startE2ECore(t, nil, func(cfg map[string]any) {
		cfg["outbounds"] = append(cfg["outbounds"].([]any), map[string]any{
			"protocol": "vless", "tag": "to-portal",
			"settings": map[string]any{
				"address": "127.0.0.1", "port": port, "id": id, "encryption": "none", "reverse": map[string]any{"tag": "back"},
			},
		})
	})
	for deadline := time.Now().Add(20 * time.Second); !connected(); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the reverse tag never became an outbound")
		}
	}
}
