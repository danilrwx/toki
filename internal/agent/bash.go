// Copyright 2026 Daniil Antoshin
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

const outputLimit = 48000

type limitedOutput struct {
	buf     bytes.Buffer
	limited bool
	cancel  context.CancelFunc
}

func (o *limitedOutput) Write(p []byte) (int, error) {
	n := len(p)
	if left := outputLimit - o.buf.Len(); n > left {
		p = p[:left]
		o.limited = true
		o.cancel()
	}

	_, err := o.buf.Write(p)

	return n, err
}

type shell interface {
	Run(context.Context, string, []string) (shellOutput, error)
}
type (
	systemShell struct{ dir string }
	shellOutput struct {
		filteredBytes     int
		Text              string
		ExitCode          int
		Limited, TimedOut bool
	}
)

func (o shellOutput) success() bool { return o.ExitCode == 0 && !o.Limited && !o.TimedOut }

func (o shellOutput) String() string {
	note := ""
	if o.Limited {
		note = " (output limited)"
	} else if o.TimedOut {
		note = " (timeout)"
	}

	return fmt.Sprintf("exit %d%s\n%s", o.ExitCode, note, o.Text)
}

func (a *Agent) bash(ctx context.Context, command string) (shellOutput, error) {
	result, err := a.runShell(ctx, command)
	if err == nil && result.success() {
		before := len(result.Text)
		result.Text = a.preview(command, result.Text)
		result.filteredBytes = before - len(result.Text)
	}

	return result, err
}

func (sh systemShell) Run(parent context.Context, command string, env []string) (shellOutput, error) {
	ctx, cancel := context.WithTimeout(parent, time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "bash", "--noprofile", "--norc", "-c", command)

	cmd.Dir = sh.dir
	cmd.Env = env

	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	out := &limitedOutput{cancel: cancel}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()

	if parent.Err() != nil {
		return shellOutput{}, parent.Err()
	}

	timeout := errors.Is(ctx.Err(), context.DeadlineExceeded)

	var exit *exec.ExitError
	if err != nil && !timeout && !out.limited && !errors.As(err, &exit) {
		return shellOutput{}, err
	}

	if cmd.ProcessState == nil {
		return shellOutput{}, err
	}

	return shellOutput{Text: strings.ToValidUTF8(out.buf.String(), "�"), ExitCode: cmd.ProcessState.ExitCode(), Limited: out.limited, TimedOut: timeout}, nil
}

func (a *Agent) runShell(ctx context.Context, command string) (shellOutput, error) {
	executor := a.shell
	if executor == nil {
		executor = systemShell{}
	}

	parent := os.Environ()
	if a.session != nil && a.session.paths.home != "" {
		parent = slices.DeleteFunc(parent, func(pair string) bool { return strings.HasPrefix(pair, "HOME=") })
		parent = append(parent, "HOME="+a.session.paths.home)
	}

	return executor.Run(ctx, command, a.bashEnv.build(parent, a.outputDir))
}
