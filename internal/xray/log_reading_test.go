package xray

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
)

type lineList struct{ lines []string }

func (l *lineList) Line(line string, _ time.Time) { l.lines = append(l.lines, line) }
func (l *lineList) Outbounds(map[string]string)   {}

const (
	accessLine  = "2026/12/26 15:45:32.857365 from 127.0.0.1:52084 accepted tcp:a.test:80 [in -> direct] email: ali"
	infoLine    = "2026/12/26 15:45:32.857366 [Info] [1] app/dispatcher: default route for tcp:a.test:80"
	warningLine = "2026/12/26 15:45:32.857367 [Warning] [1] proxy/x: something odd"
)

func TestReadEveryLineKeepsTheAdminsOwnLogAsItWas(t *testing.T) {
	dir := t.TempDir()
	access, errorsPath := filepath.Join(dir, "access.log"), filepath.Join(dir, "error.log")
	quote := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	for name, tc := range map[string]struct {
		section             string
		access, errors, own []string
	}{
		"default: only warnings, in the panel's log": {`{"access":"none","error":"","loglevel":"warning"}`, nil, nil, []string{warningLine}},
		"both in files at info": {
			`{"access":` + quote(access) + `,"error":` + quote(errorsPath) + `,"logLevel":"info"}`,
			[]string{accessLine},
			[]string{infoLine, warningLine},
			nil,
		},
		"access in the panel's log, errors off": {`{"access":"","error":"none"}`, nil, nil, []string{accessLine}},
		"everything off":                        {`{"access":"","error":"","loglevel":"none"}`, nil, nil, nil},
		"only errors":                           {`{"access":"none","loglevel":"error"}`, nil, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			_ = os.Remove(access)
			_ = os.Remove(errorsPath)
			section := ReadEveryLine(json_util.RawMessage(tc.section))
			var core struct{ Access, Error, LogLevel string }
			if err := json.Unmarshal(section, &core); err != nil {
				t.Fatal(err)
			}
			if core.Access != "" || core.Error != "" || core.LogLevel != "info" {
				t.Fatalf("the core is told %+v, want everything on its output", core)
			}
			reader := &lineList{}
			kept := newKeptLog(section, reader)
			var own []string
			for _, line := range []string{accessLine, infoLine, warningLine} {
				if kept.take(line, time.Now()) {
					own = append(own, line)
				}
			}
			kept.close()
			if len(reader.lines) != 3 {
				t.Fatalf("the reader saw %d lines, want all 3", len(reader.lines))
			}
			if !slices.Equal(own, tc.own) {
				t.Errorf("panel log got %q, want %q", own, tc.own)
			}
			for path, want := range map[string][]string{access: tc.access, errorsPath: tc.errors} {
				data, _ := os.ReadFile(path)
				if got := strings.Fields(strings.ReplaceAll(string(data), " ", "_")); !slices.Equal(got, underscored(want)) {
					t.Errorf("%s holds %q, want %q", filepath.Base(path), got, want)
				}
			}
		})
	}
}

func underscored(lines []string) []string {
	out := []string{}
	for _, l := range lines {
		out = append(out, strings.ReplaceAll(l, " ", "_"))
	}
	return out
}

func TestLogPathsAreTheAdminsWhileEveryLineIsRead(t *testing.T) {
	t.Setenv("XUI_BIN_FOLDER", t.TempDir())
	section := ReadEveryLine(json_util.RawMessage(`{"access":"/var/log/x-ui/access.log","error":"none"}`))
	if err := os.WriteFile(GetConfigPath(), []byte(`{"log":`+string(section)+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	access, _ := GetAccessLogPath()
	errorPath, _ := GetErrorLogPath()
	if access != "/var/log/x-ui/access.log" || errorPath != "none" {
		t.Fatalf("paths = %q and %q, want the admin's own", access, errorPath)
	}
}

func TestLastLineSurvivesTheLinesOnlyTheReaderWants(t *testing.T) {
	lw := NewLogWriter()
	lw.kept = newKeptLog(ReadEveryLine(json_util.RawMessage(`{"access":"none"}`)), &lineList{})
	_, _ = lw.Write([]byte("Failed to start: bad config\n" + accessLine + "\n" + infoLine + "\n"))
	if got := lw.LastLine(); got != "Failed to start: bad config" {
		t.Fatalf("LastLine = %q, want the reason the core gave", got)
	}
}
