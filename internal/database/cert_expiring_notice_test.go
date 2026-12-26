package database

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestNewNoticesJoinASavedChoiceOnce(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	if err := InitDB(config.GetDBPath()); err != nil {
		t.Fatalf("init db: %v", err)
	}
	t.Cleanup(func() { _ = CloseDB() })
	if err := db.Where("seeder_name IN ?", []string{"CertExpiringNotice", "TunnelDownNotice"}).Delete(&model.HistoryOfSeeders{}).Error; err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"tgEnabledEvents": "node.down", "smtpEnabledEvents": ""} {
		if err := db.Create(&model.Setting{Key: key, Value: value}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := runSeeders(false); err != nil {
			t.Fatal(err)
		}
	}
	for key, want := range map[string]string{"tgEnabledEvents": "node.down,cert.expiring,tunnel.down,tunnel.up", "smtpEnabledEvents": ""} {
		var got model.Setting
		if err := db.Where("key = ?", key).First(&got).Error; err != nil {
			t.Fatal(err)
		}
		if got.Value != want {
			t.Errorf("%s = %q, want %q", key, got.Value, want)
		}
	}
}
