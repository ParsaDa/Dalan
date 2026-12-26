package service

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
)

func openSiteLog(t *testing.T, emails ...string) *SiteLogService {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dir)
	dbtest.InitDB(t, filepath.Join(dir, "x-ui.db"))
	for _, email := range emails {
		if err := database.GetDB().Create(&model.ClientRecord{Email: email, SubID: "sub-" + email}).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := &SiteLogService{}
	if err := s.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	s.xray.IsNeedRestartAndSetFalse()
	return s
}

func visit(t *testing.T, email, host string) {
	t.Helper()
	siteLog.tracker.Outbounds(map[string]string{"blocked": "blackhole"})
	line := "2026/12/26 16:16:14.249853 from 127.0.0.1:52402 accepted tcp:" + host + ":443 [in-1 -> blocked] email: " + email
	siteLog.tracker.Line(line, time.Now().Add(-time.Minute))
}

func reported(t *testing.T, s *SiteLogService) []string {
	t.Helper()
	report, err := s.Report(SiteReportQuery{})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, v := range report.Visits {
		got = append(got, v.Email+" "+v.Host+" "+v.Service+" "+v.Outcome)
	}
	slices.Sort(got)
	return got
}

func TestOnlyASwitchedOnClientIsRecordedAndSwitchingOffDeletesIt(t *testing.T) {
	s := openSiteLog(t, "ali", "sara")
	if err := s.Record([]string{"nobody"}, true); err == nil {
		t.Error("a client that does not exist was switched on")
	}
	if err := s.Record([]string{"ali"}, true); err != nil {
		t.Fatal(err)
	}
	if !s.xray.IsNeedRestartAndSetFalse() {
		t.Error("the first recorded client did not ask for the core that reports every connection")
	}
	visit(t, "ali", "www.youtube.com")
	visit(t, "sara", "www.tiktok.com")
	if got := reported(t, s); !slices.Equal(got, []string{"ali www.youtube.com youtube blocked"}) {
		t.Fatalf("report = %v, want only ali's visit", got)
	}

	if err := s.Record([]string{"sara"}, true); err != nil {
		t.Fatal(err)
	}
	if s.xray.IsNeedRestartAndSetFalse() {
		t.Error("a second client restarted the core again")
	}
	if err := s.Record([]string{"ali"}, false); err != nil {
		t.Fatal(err)
	}
	visit(t, "ali", "discord.com")
	visit(t, "sara", "kick.com")
	if got := reported(t, s); !slices.Equal(got, []string{"sara kick.com kick blocked"}) {
		t.Fatalf("report = %v, want nothing of ali once switched off", got)
	}
	if err := s.Record([]string{"sara"}, false); err != nil {
		t.Fatal(err)
	}
	if !s.xray.IsNeedRestartAndSetFalse() {
		t.Error("the core still reports every connection with no client recorded")
	}
}

func TestSyncSendsOnlyWhatIsNewAndLeavesTheServersOwnChoiceAlone(t *testing.T) {
	s := openSiteLog(t, "ali", "sara")
	if err := s.Record([]string{"sara"}, true); err != nil {
		t.Fatal(err)
	}
	sync := func(emails []string, epoch string, rev int64) (*runtime.SiteSyncResult, []string) {
		t.Helper()
		result, err := s.Sync(runtime.SiteSyncRequest{Emails: emails, Epoch: epoch, Rev: rev})
		if err != nil {
			t.Fatal(err)
		}
		hosts := []string{}
		for _, row := range result.Rows {
			hosts = append(hosts, row.Email+" "+row.Host)
		}
		return result, hosts
	}
	first, _ := sync([]string{"ali"}, "", 0)
	visit(t, "ali", "x.com")
	visit(t, "sara", "kick.com")
	second, hosts := sync([]string{"ali"}, first.Epoch, 0)
	if !slices.Equal(hosts, []string{"ali x.com"}) {
		t.Fatalf("sent %v, want only the client the manager asked for", hosts)
	}
	visit(t, "ali", "discord.com")
	if _, hosts = sync([]string{"ali"}, first.Epoch, second.Rows[0].Rev); !slices.Equal(hosts, []string{"ali discord.com"}) {
		t.Errorf("sent %v, want only the visit after the last one copied", hosts)
	}
	if _, hosts = sync([]string{"ali"}, "another installation", second.Rows[0].Rev); len(hosts) != 2 {
		t.Errorf("sent %v to a manager that copied from another installation, want both visits", hosts)
	}

	sync(nil, first.Epoch, 0)
	if got := reported(t, s); !slices.Equal(got, []string{"sara kick.com kick blocked"}) {
		t.Errorf("report = %v after the manager let go of ali, want sara's own recording kept", got)
	}
}

func TestARenamedClientKeepsItsRecordingAndADeletedOneLosesIt(t *testing.T) {
	s := openSiteLog(t, "ali")
	db := database.GetDB()
	if err := s.Record([]string{"ali"}, true); err != nil {
		t.Fatal(err)
	}
	visit(t, "ali", "x.com")
	reported(t, s)
	if err := db.Model(&model.ClientRecord{}).Where("email = ?", "ali").Update("email", "ali2").Error; err != nil {
		t.Fatal(err)
	}
	if err := renameClientHistoryTx(db, "ali", "ali2", "panel", true); err != nil {
		t.Fatal(err)
	}
	if err := s.apply(); err != nil {
		t.Fatal(err)
	}
	visit(t, "ali2", "kick.com")
	if got := reported(t, s); !slices.Equal(got, []string{"ali2 kick.com kick blocked", "ali2 x.com x blocked"}) {
		t.Fatalf("report = %v after the rename, want both visits under the new name", got)
	}

	if err := db.Where("email = ?", "ali2").Delete(&model.ClientRecord{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.apply(); err != nil {
		t.Fatal(err)
	}
	if got := reported(t, s); len(got) != 0 {
		t.Errorf("report = %v after the client was deleted, want nothing", got)
	}
}
