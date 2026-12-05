package service

import (
	"errors"
	"testing"
)

func TestTheDoctorNamesEachThingATunnelNeedsAndWhatIsWrongWithIt(t *testing.T) {
	newTunnelDB(t)
	probes := doctorProbes{
		euid:         func() int { return 0 },
		packetSocket: func() error { return errors.New("address family not supported by protocol") },
		tun:          func() error { return nil },
		lookPath: func(name string) error {
			if name == "iptables" {
				return errors.New("not found")
			}
			return nil
		},
		binWritable: func() error { return nil },
	}
	got := map[string]DoctorCheck{}
	for _, c := range runDoctor(probes, func(id string) (EngineInfo, error) {
		return EngineInfo{Engine: id, Installed: id != "ctunnel", Version: "v1"}, nil
	}) {
		got[c.ID] = c
	}
	want := map[string]string{
		"root": "ok", "packet": "bad", "tun": "ok", "tool-ip": "ok", "tool-iptables": "bad", "bin": "ok",
		"engine-backpack": "ok", "engine-rakhsh": "ok", "engine-ctunnel": "warn", "engine-tor": "ok",
	}
	for id, status := range want {
		if got[id].Status != status {
			t.Errorf("%s = %+v, want %s", id, got[id], status)
		}
	}
	if got["packet"].Detail == "" || got["engine-ctunnel"].Fix != "install:ctunnel" {
		t.Fatalf("packet = %+v, ctunnel = %+v: a failed check carries its reason and a missing engine its fix", got["packet"], got["engine-ctunnel"])
	}
}

func TestTheDoctorSaysWhenThePanelIsNotRoot(t *testing.T) {
	newTunnelDB(t)
	probes := doctorProbes{
		euid: func() int { return 1000 }, packetSocket: func() error { return nil }, tun: func() error { return nil },
		lookPath: func(string) error { return nil }, binWritable: func() error { return nil },
	}
	for _, c := range runDoctor(probes, func(id string) (EngineInfo, error) { return EngineInfo{Engine: id, Installed: true}, nil }) {
		if c.ID == "root" && c.Status != "bad" {
			t.Fatalf("root check = %+v, want bad for uid 1000", c)
		}
	}
}
