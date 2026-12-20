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

package terminal

import (
	"context"
	"io"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/charmbracelet/x/term"
)

func Browser(out io.Writer) func(context.Context, string) {
	if file, ok := out.(*os.File); ok && term.IsTerminal(file.Fd()) {
		return openBrowser
	}

	return nil
}

// Pass one URL argument, never a shell command. In a Box session xdg-open
// also forwards the loopback redirect_uri to the browser on the host.
func openBrowser(ctx context.Context, link string) {
	opener := os.Getenv("BROWSER")
	if opener == "0" {
		return
	}

	if opener == "" {
		opener = "xdg-open"
		if runtime.GOOS == "darwin" {
			opener = "open"
		}
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	_ = exec.CommandContext(ctx, opener, link).Run()
}
