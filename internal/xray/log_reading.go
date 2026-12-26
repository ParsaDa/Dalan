package xray

import (
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
)

// LineReader follows the core's log. Its methods must not call back into a Process.
type LineReader interface {
	Line(line string, now time.Time)
	Outbounds(protocols map[string]string)
}

// SiteReader receives the managed core's lines while its config was built with ReadEveryLine. Set from the web layer.
var SiteReader LineReader

// keptLogKeys are where ReadEveryLine keeps the admin's own values; the core ignores keys it does not know.
var keptLogKeys = map[string]string{"access": "panelAccess", "error": "panelError", "loglevel": "panelLoglevel"}

// ReadEveryLine returns a log section that sends every connection's lines to the panel, which then
// writes what the admin's own settings would have logged.
func ReadEveryLine(section json_util.RawMessage) json_util.RawMessage {
	parsed := map[string]any{}
	if len(section) > 0 {
		if err := json.Unmarshal(section, &parsed); err != nil || parsed == nil {
			return section
		}
	}
	own := map[string]string{"access": "", "error": "", "loglevel": "warning"}
	for key, value := range parsed {
		lower := strings.ToLower(key)
		if _, ok := own[lower]; !ok {
			continue
		}
		if text, ok := value.(string); ok && (text != "" || lower != "loglevel") {
			own[lower] = text
		}
		delete(parsed, key)
	}
	for key, value := range own {
		parsed[keptLogKeys[key]] = value
	}
	parsed["access"], parsed["error"], parsed["loglevel"] = "", "", "info"
	if strings.EqualFold(own["loglevel"], "debug") {
		parsed["loglevel"] = "debug"
	}
	out, err := json.Marshal(parsed)
	if err != nil {
		return section
	}
	return out
}

var logLevels = map[string]int{"error": 1, "warning": 2, "info": 3, "debug": 4}

// keptLog does with each line what the core would have done under the admin's own settings.
type keptLog struct {
	access, errors logTarget
	level          int
	reader         LineReader
}

// logTarget is one log destination: nowhere, the panel's own log, or a file.
type logTarget struct {
	off  bool
	path string
	file *os.File
}

func newKeptLog(section json_util.RawMessage, reader LineReader) *keptLog {
	var own struct {
		Access *string `json:"panelAccess"`
		Error  string  `json:"panelError"`
		Level  string  `json:"panelLoglevel"`
	}
	if json.Unmarshal(section, &own) != nil || own.Access == nil {
		return nil
	}
	level := strings.ToLower(own.Level)
	k := &keptLog{access: target(*own.Access), errors: target(own.Error), level: logLevels[level], reader: reader}
	if level == "none" {
		k.access.off, k.errors.off = true, true
	} else if k.level == 0 {
		k.level = logLevels["warning"]
	}
	return k
}

func target(value string) logTarget {
	if value == "none" {
		return logTarget{off: true}
	}
	return logTarget{path: value}
}

// take reads a line and reports whether it still belongs in the panel's own log.
func (k *keptLog) take(line string, now time.Time) bool {
	if k.reader != nil {
		k.reader.Line(line, now)
	}
	const stamp = len("2006/01/02 15:04:05.000000 ")
	if len(line) <= stamp || line[4] != '/' || line[stamp-1] != ' ' {
		return true
	}
	if line[stamp] != '[' {
		return k.access.take(line)
	}
	name, _, _ := strings.Cut(line[stamp+1:], "]")
	if logLevels[strings.ToLower(name)] > k.level {
		return false
	}
	return k.errors.take(line)
}

func (t *logTarget) take(line string) bool {
	if t.off {
		return false
	}
	if t.path == "" {
		return true
	}
	if t.file == nil {
		file, err := os.OpenFile(t.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			logger.Warning("Unable to open the Xray log file:", t.path, "-", err)
			t.off = true
			return false
		}
		t.file = file
	}
	_, _ = t.file.WriteString(line + "\n")
	return false
}

func (k *keptLog) close() {
	for _, t := range []*logTarget{&k.access, &k.errors} {
		if t.file != nil {
			_ = t.file.Close()
			t.file = nil
		}
	}
}

// watch prepares the writer for a config built with ReadEveryLine; any other config leaves it as it was.
func (lw *LogWriter) watch(config *Config) {
	if config == nil {
		return
	}
	lw.mu.Lock()
	lw.kept = newKeptLog(config.LogConfig, SiteReader)
	lw.mu.Unlock()
	announceOutbounds(config)
}

func announceOutbounds(config *Config) {
	if SiteReader == nil || config == nil {
		return
	}
	var outbounds []struct {
		Tag      string `json:"tag"`
		Protocol string `json:"protocol"`
	}
	if json.Unmarshal(config.OutboundConfigs, &outbounds) != nil {
		return
	}
	protocols := make(map[string]string, len(outbounds))
	for _, o := range outbounds {
		protocols[o.Tag] = strings.ToLower(o.Protocol)
	}
	SiteReader.Outbounds(protocols)
}
