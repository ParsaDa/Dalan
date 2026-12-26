package database

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestExpireWarningDefaultReplacesTheOldZeroOnce(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	if err := InitDB(config.GetDBPath()); err != nil {
		t.Fatalf("init db: %v", err)
	}
	t.Cleanup(func() { _ = CloseDB() })
	stored := func() []model.Setting {
		t.Helper()
		var rows []model.Setting
		if err := db.Where("key = ?", "expireDiff").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		return rows
	}
	rerun := func(value string) {
		t.Helper()
		if err := db.Where("seeder_name = ?", "ExpireWarningDefault").Delete(&model.HistoryOfSeeders{}).Error; err != nil {
			t.Fatal(err)
		}
		db.Where("key = ?", "expireDiff").Delete(&model.Setting{})
		if err := db.Create(&model.Setting{Key: "expireDiff", Value: value}).Error; err != nil {
			t.Fatal(err)
		}
		if err := runSeeders(false); err != nil {
			t.Fatal(err)
		}
	}
	rerun("3")
	if rows := stored(); len(rows) != 1 || rows[0].Value != "3" {
		t.Fatalf("a chosen warning changed: %+v", rows)
	}
	rerun("0")
	if rows := stored(); len(rows) != 0 {
		t.Fatalf("the old zero default stayed: %+v", rows)
	}
	if err := db.Create(&model.Setting{Key: "expireDiff", Value: "0"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := runSeeders(false); err != nil {
		t.Fatal(err)
	}
	if rows := stored(); len(rows) != 1 || rows[0].Value != "0" {
		t.Fatalf("a zero chosen after the update was replaced: %+v", rows)
	}
}
