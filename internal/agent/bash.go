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
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	outputLimit     = 48000
	outputFileLimit = 16 << 20
)

// Keep the first half and a rolling last half. Spill only on the first
// overflow; a full disk must not change the command's exit status.
type limitedOutput struct {
	dir        string
	buf        []byte
	total      int64
	file       *os.File
	fileErr    error
	incomplete bool
}

func (o *limitedOutput) save(p []byte, offset int64) {
	if o.file == nil || o.fileErr != nil || offset >= outputFileLimit {
		return
	}

	p = p[:min(int64(len(p)), outputFileLimit-offset)]

	n, err := o.file.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}

	o.fileErr = err
}

func (o *limitedOutput) Write(p []byte) (int, error) {
	n := len(p)
	before := o.total

	o.total += int64(n)
	if o.total <= outputLimit {
		o.buf = append(o.buf, p...)
		return n, nil
	}

	if before <= outputLimit && o.dir != "" {
		o.file, o.fileErr = os.CreateTemp(o.dir, "*.log")
		o.save(o.buf, 0)
	}

	o.save(p, before)

	if len(o.buf) < outputLimit {
		k := outputLimit - len(o.buf)
		o.buf = append(o.buf, p[:k]...)
		p = p[k:]
	}
	// Tail positions are indexed by absolute byte offset after the initial buffer.
	tail := o.buf[outputLimit/2:]
	if len(p) > len(tail) {
		p = p[len(p)-len(tail):]
	}

	pos := (o.total - int64(len(p)) - outputLimit) % int64(len(tail))
	k := copy(tail[pos:], p)
	copy(tail, p[k:])

	return n, nil
}

func (o *limitedOutput) discard() {
	if o.file != nil {
		_ = o.file.Close()
		_ = os.Remove(o.file.Name())
	}
}

func (o *limitedOutput) result() (string, bool) {
	if o.total <= outputLimit {
		return string(o.buf), false
	}

	if o.file != nil {
		if err := o.file.Close(); o.fileErr == nil {
			o.fileErr = err
		}
	}

	note := fmt.Sprintf("%d bytes omitted", o.total-outputLimit)
	switch {
	case o.fileErr != nil:
		if o.file != nil {
			_ = os.Remove(o.file.Name())
		}

		note += "; saving full output failed"
	case o.file != nil:
		path := `"$TOKI_OUTPUT/` + filepath.Base(o.file.Name()) + `"`
		if o.total > outputFileLimit {
			note += "; saved output truncated at 16 MiB: " + path
		} else if o.incomplete {
			note += "; captured output: " + path
		} else {
			note += "; full output: " + path
		}
	}

	tail := o.buf[outputLimit/2:]
	pos := (o.total - outputLimit) % int64(len(tail))

	return string(o.buf[:outputLimit/2]) + "\n[" + note + "]\n" + string(tail[pos:]) + string(tail[:pos]), true
}

type shell interface {
	Run(context.Context, string, []string) (shellOutput, error)
}
type (
	systemShell struct {
		dir, outputDir string
		watch          *task
	}
	shellOutput struct {
		detached      bool
		filteredBytes int
		Text          string
		ExitCode      int
		Limited       bool
	}
)

func (o shellOutput) success() bool { return o.ExitCode == 0 }

func (o shellOutput) String() string {
	if o.detached {
		return o.Text
	}

	note := ""
	if o.Limited {
		note = " (output limited)"
	}

	return fmt.Sprintf("exit %d%s\n%s", o.ExitCode, note, o.Text)
}

func (a *Agent) bash(ctx context.Context, command string) (shellOutput, error) {
	if load := a.bashEnv.SkillCommand; load != nil {
		cmd := strings.TrimSpace(command)
		if words := strings.Fields(cmd); len(words) > 0 && words[0] == "skill" {
			if len(words) == 1 || strings.ContainsAny(cmd, "\r\n") {
				return shellOutput{ExitCode: 2, Text: "usage: skill NAME [NAME...]"}, nil
			}

			return a.skillCommand(ctx, load, words[1:])
		}
	}

	result, err := a.runShell(ctx, command, false)
	if err == nil && result.success() && !result.Limited && !result.detached {
		before := len(result.Text)
		result.Text = a.preview(command, result.Text)
		result.filteredBytes = before - len(result.Text)
	}

	return result, err
}

func (sh systemShell) Run(parent context.Context, command string, env []string) (shellOutput, error) {
	cmd := exec.CommandContext(parent, "bash", "--noprofile", "--norc", "-c", command)

	cmd.Dir = sh.dir
	cmd.Env = env

	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	out := &limitedOutput{dir: sh.outputDir}

	cmd.Stdout, cmd.Stderr = out, out
	if sh.watch != nil {
		cmd.Stdout, cmd.Stderr = sh.watch, sh.watch
	}

	err := cmd.Start()
	if err == nil {
		err = cmd.Wait()
		if sh.watch != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}

	if parent.Err() != nil {
		out.discard()
		return shellOutput{}, parent.Err()
	}

	// Bash can exit successfully while a background process still holds a pipe open.
	out.incomplete = errors.Is(err, exec.ErrWaitDelay)

	var exit *exec.ExitError
	if cmd.ProcessState == nil || (err != nil && !out.incomplete && !errors.As(err, &exit)) {
		out.discard()
		return shellOutput{}, err
	}

	result := out.shellResult(cmd.ProcessState.ExitCode())

	if out.incomplete {
		result.Limited = true
		result.Text = "[Bash exited before the output streams closed; output may be incomplete. Background processes may still be running.]\n" + result.Text
	}

	return result, nil
}

func (out *limitedOutput) shellResult(code int) shellOutput {
	text, limited := out.result()
	text = strings.ToValidUTF8(text, "�")

	result := shellOutput{Text: text, ExitCode: code, Limited: limited}
	if limited {
		// Leave room for the exit status when counting bytes on 32-bit builds.
		result.filteredBytes = int(min(out.total, int64(math.MaxInt-128))) - len(text)
	}

	return result
}

func (a *Agent) runShell(ctx context.Context, command string, private bool) (shellOutput, error) {
	executor := a.shell
	if executor == nil {
		sh := systemShell{}
		if a.session != nil {
			sh.dir = a.session.paths.cwd
		}

		if !private {
			sh.outputDir = a.outputDir
		}

		executor = sh
	}

	if sh, ok := executor.(systemShell); ok && a.tasks != nil && !private {
		return a.tasks.foreground(ctx, sh, command, a.shellEnvironment())
	}

	return executor.Run(ctx, command, a.shellEnvironment())
}

func (a *Agent) shellEnvironment() []string {
	parent := os.Environ()
	if key := a.provider.KeyEnv; key != "" {
		parent = slices.DeleteFunc(parent, func(pair string) bool { return strings.HasPrefix(pair, key+"=") })
	}

	if a.session != nil && a.session.paths.home != "" {
		parent = slices.DeleteFunc(parent, func(pair string) bool { return strings.HasPrefix(pair, "HOME=") })
		parent = append(parent, "HOME="+a.session.paths.home)
	}

	return a.bashEnv.build(parent, a.outputDir)
}
