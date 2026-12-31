package files

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// HelperCommand is the x-ui subcommand that does one change outside the service's sandbox.
const HelperCommand = "files-helper"

type helperJob struct {
	Options Options `json:"options"`
	Op      Op      `json:"op"`
	// Unlocked tells that the system folders were open when the change was asked for.
	Unlocked bool `json:"unlocked"`
}

type helperAnswer struct {
	Result FileResult `json:"result"`
	Error  string     `json:"error"`
}

// systemdHelper runs a change as a short unit of its own: the service's sandbox keeps /etc, /usr and
// the homes read-only for everything else the panel does.
func systemdHelper(opt Options) func(Op, bool) (FileResult, error) {
	// INVOCATION_ID is set by systemd, so without it there is no sandbox to leave.
	run, err := exec.LookPath("systemd-run")
	if err != nil || os.Getenv("INVOCATION_ID") == "" {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil
	}
	return func(op Op, unlocked bool) (FileResult, error) {
		in, err := json.Marshal(helperJob{Options: opt, Op: op, Unlocked: unlocked})
		if err != nil {
			return FileResult{}, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		defer cancel()
		cmd := exec.CommandContext(ctx, run, "--quiet", "--collect", "--wait", "--pipe", "--", self, HelperCommand)
		var out, errs bytes.Buffer
		cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(in), &out, &errs
		runErr := cmd.Run()
		var answer helperAnswer
		if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
			return FileResult{}, fmt.Errorf("the change could not be started: %w", errors.Join(runErr, errors.New(strings.TrimSpace(errs.String()))))
		}
		if answer.Error != "" {
			return answer.Result, errors.New(answer.Error)
		}
		return answer.Result, nil
	}
}

// RunHelper is the other end of systemdHelper. The panel checked the rules before; they are checked
// again here because links may have changed meanwhile.
func RunHelper(in io.Reader, out io.Writer) error {
	var job helperJob
	if err := json.NewDecoder(in).Decode(&job); err != nil {
		return err
	}
	s, err := New(job.Options)
	if err != nil {
		return err
	}
	s.helper = nil
	if job.Unlocked {
		s.Unlock()
	}
	res, err := s.step(context.Background(), job.Op, func(int64, int64) {})
	answer := helperAnswer{Result: res}
	if err != nil {
		answer.Error = err.Error()
	}
	return json.NewEncoder(out).Encode(answer)
}
