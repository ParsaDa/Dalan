package job

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
)

func TestExpiringCertificateIsAnnouncedOnceAndItsAlertClosesAfterRenewal(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dir)
	dbtest.InitDB(t, filepath.Join(dir, "x-ui.db"))
	bus := eventbus.New(0)
	events := make(chan *eventbus.CertificateData, 8)
	bus.Subscribe("test", func(e eventbus.Event) {
		if data, ok := e.Data.(*eventbus.CertificateData); ok {
			events <- data
		}
	})
	before := EventBus
	EventBus = bus
	t.Cleanup(func() { bus.Stop(); EventBus = before })

	now := time.Now()
	cert := &model.Certificate{
		Name: "example.com", Source: model.CertSourceUpload, Domains: []string{"example.com"}, Folder: "f",
		NotBefore: now.Add(-80 * 24 * time.Hour).Unix(), NotAfter: now.Add(10*24*time.Hour + time.Hour).Unix(), LastError: "port 80 is taken",
	}
	if err := database.GetDB().Create(cert).Error; err != nil {
		t.Fatal(err)
	}
	j := NewAlertsJob()
	j.Run()
	select {
	case got := <-events:
		if got.Name != "example.com" || got.DaysLeft != 10 || got.Error != "port 80 is taken" {
			t.Fatalf("announced %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was announced")
	}
	open := func() int64 {
		var n int64
		if err := database.GetDB().Model(&model.Alert{}).Where("kind = ? AND resolved_at = 0", model.AlertCertExpiring).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	j.Run()
	if open() != 1 {
		t.Fatalf("%d open alerts, want 1", open())
	}
	if err := database.GetDB().Model(cert).Update("not_after", now.Add(90*24*time.Hour).Unix()).Error; err != nil {
		t.Fatal(err)
	}
	j.Run()
	if open() != 0 {
		t.Fatal("the alert is still open after the renewal")
	}
	select {
	case again := <-events:
		t.Fatalf("announced a second time: %+v", again)
	case <-time.After(100 * time.Millisecond):
	}
}
