package service

import (
	"testing"
)

func TestEngineInfoSaysHowManyOfAnEnginesTunnelsAreRunning(t *testing.T) {
	svc := newTunnelDB(t)
	fakeBackpack(t)
	if _, err := svc.CreatePortal(backpackPortalSpec(), nil); err != nil {
		t.Fatalf("CreatePortal: %v", err)
	}
	info, err := svc.EngineInfo("backpack")
	if err != nil {
		t.Fatal(err)
	}
	if info.Tunnels != 1 || info.Running != 1 {
		t.Fatalf("running engine = %d of %d tunnels, want 1 of 1", info.Running, info.Tunnels)
	}
	if err := svc.ControlEngine("backpack", EngineStop); err != nil {
		t.Fatal(err)
	}
	info, _ = svc.EngineInfo("backpack")
	if info.Tunnels != 1 || info.Running != 0 {
		t.Fatalf("stopped engine = %d of %d tunnels, want 0 of 1: the dashboard shows whether a stop took", info.Running, info.Tunnels)
	}
}
