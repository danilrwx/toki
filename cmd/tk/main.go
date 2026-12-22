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

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"golang.org/x/mod/semver"

	"github.com/danilrwx/toki/internal/cli"
)

var version = "dev"

// exitProcess is swappable in tests so main never terminates the test process.
var exitProcess = os.Exit

func main() {
	if err := run(context.Background(), os.Args[1:], version, os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "tk:", err)
		exitProcess(1)
	}
}

func run(parent context.Context, args []string, version string, in *os.File, out, errOut io.Writer) error {
	if info, ok := debug.ReadBuildInfo(); ok && version == "dev" && semver.IsValid(info.Main.Version) && semver.Prerelease(info.Main.Version) == "" && semver.Build(info.Main.Version) == "" {
		version = info.Main.Version
	}

	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()

	context.AfterFunc(ctx, func() { _ = in.Close() })

	return cli.Run(ctx, args, version, in, out, errOut)
}
