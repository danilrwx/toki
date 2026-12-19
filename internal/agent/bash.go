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

	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "LANG=C.UTF-8"}
	if a.outputDir != "" {
		cmd.Env = append(cmd.Env, "TOKI_OUTPUT="+a.outputDir)
	}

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
