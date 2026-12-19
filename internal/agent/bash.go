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

func (a *Agent) bash(parent context.Context, command string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "bash", "--noprofile", "--norc", "-c", command)

	cmd.Env = a.bashEnv.build(os.Environ(), a.outputDir)

	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	out := &limitedOutput{cancel: cancel}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()

	if parent.Err() != nil {
		return "", parent.Err()
	}

	var (
		exit *exec.ExitError
		note string
	)

	switch {
	case out.limited:
		note = " (output limited)"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		note = " (timeout)"
	case err != nil && !errors.As(err, &exit):
		return "", err
	}

	text := strings.ToValidUTF8(out.buf.String(), "�")
	if err == nil && note == "" {
		text = a.preview(command, text)
	}

	return fmt.Sprintf("exit %d%s\n%s", cmd.ProcessState.ExitCode(), note, text), nil
}
