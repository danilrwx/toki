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

// Package codex queries the local Codex app server for subscription limits.
package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/proxyenv"
)

func Limits(parent context.Context, home, proxy string) (agent.Limits, error) {
	var limits agent.Limits

	if home == "" {
		var err error

		home, err = os.UserHomeDir()
		if err != nil {
			return limits, err
		}
	}

	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "codex", "app-server", "--listen", "stdio://")
	// The npm launcher may spawn a native child holding the stdout pipe.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Dir = home
	cmd.Env = proxyenv.Override(proxyenv.Append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}), proxy)

	for _, name := range []string{
		"CODEX_HOME", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "SSL_CERT_FILE",
	} {
		if v, ok := os.LookupEnv(name); ok {
			cmd.Env = append(cmd.Env, name+"="+v)
		}
	}

	in, err := cmd.StdinPipe()
	if err != nil {
		return limits, err
	}

	out, err := cmd.StdoutPipe()
	if err != nil {
		return limits, err
	}

	if err = cmd.Start(); err != nil {
		return limits, errors.New("cannot start codex app-server · check that Codex CLI is installed")
	}

	defer func() { _ = in.Close(); cancel(); _ = cmd.Wait() }()

	return readLimits(out, in)
}

func readLimits(out io.Reader, in io.Writer) (agent.Limits, error) {
	var limits agent.Limits

	const (
		init  = `{"id":1,"method":"initialize","params":{"clientInfo":{"name":"toki","version":"1.0"}}}`
		query = `{"method":"initialized"}
{"id":2,"method":"account/rateLimits/read","params":{"excludeResetCreditDetails":true}}`
	)

	if _, err := io.WriteString(in, init+"\n"); err != nil {
		return limits, err
	}

	type window struct {
		Used    *float64 `json:"usedPercent"`
		Minutes int      `json:"windowDurationMins"`
		Reset   int64    `json:"resetsAt"`
	}

	type snapshot struct{ Primary, Secondary window }

	scan := bufio.NewScanner(io.LimitReader(out, 4<<20))
	scan.Buffer(nil, 1<<20)

	want := 1

	for scan.Scan() {
		var msg struct {
			ID     int
			Error  json.RawMessage
			Result struct {
				RateLimits          snapshot
				RateLimitsByLimitID map[string]snapshot
			}
		}
		if json.Unmarshal(scan.Bytes(), &msg) != nil || msg.ID != want {
			continue
		}

		if len(msg.Error) > 0 && string(msg.Error) != "null" {
			return limits, errors.New("codex could not read account limits · check codex login status")
		}

		if want == 1 {
			if _, err := io.WriteString(in, query+"\n"); err != nil {
				return limits, err
			}

			want = 2

			continue
		}

		quota, ok := msg.Result.RateLimitsByLimitID["codex"]
		if !ok {
			quota = msg.Result.RateLimits
		}

		for _, w := range []window{quota.Primary, quota.Secondary} {
			if w.Used != nil {
				limits.Observe(w.Minutes, *w.Used, w.Reset)
			}
		}

		return limits, nil
	}

	return limits, errors.New("codex CLI did not return limits · check the connection and CLI version")
}
