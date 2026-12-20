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

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/term"

	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/terminal"
)

func login(ctx context.Context, cfg config.File, args []string, in *os.File, out io.Writer) error {
	if len(args) == 1 {
		for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
			p := cfg.Providers[name]
			if p.Auth != "none" {
				fmt.Fprintf(out, "tk %s %s\t%s\n", args[0], name, p.LoginLabel(name))
			}
		}

		return nil
	}

	if len(args) != 2 {
		return errors.New("usage: tk login|logout PROVIDER (never pass a key as an argument)")
	}

	name := args[1]

	p, ok := cfg.Providers[name]
	if !ok || p.Auth == "none" {
		return errors.New("select a provider from tk login")
	}

	profile := p.Profile(name)
	if args[0] == "logout" {
		if err := profile.Logout(); err != nil {
			return err
		}

		fmt.Fprintln(out, "Removed local credential for", name)

		if os.Getenv(p.KeyEnv) != "" {
			fmt.Fprintln(out, p.KeyEnv, "is still set")
		}

		return nil
	}

	if profile.ChatGPT {
		profile.OpenURL = terminal.Browser(out)
		if err := profile.Login(ctx, out); err != nil {
			return err
		}

		fmt.Fprintf(out, "Signed in with ChatGPT. List models: tk models %s\n", name)

		return nil
	}

	if os.Getenv(p.KeyEnv) != "" {
		return fmt.Errorf("%s is already set; unset it before saving a key", p.KeyEnv)
	}

	if !term.IsTerminal(in.Fd()) {
		return errors.New("login requires a terminal for hidden input")
	}

	if p.Discovery {
		fmt.Fprintln(out, "After saving, Toki will request this provider’s /models catalog.")
	}

	fmt.Fprintf(out, "%s · %s\nAPI key (hidden): ", name, p.BaseURL)

	data, err := term.ReadPassword(in.Fd())

	fmt.Fprintln(out)

	if err != nil {
		return err
	}

	key := strings.TrimSpace(string(data))
	clear(data)

	if key == "" || strings.IndexFunc(key, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) != -1 {
		return errors.New("invalid API key")
	}

	if err := profile.SaveKey(key); err != nil {
		return err
	}

	fmt.Fprintln(out, "Saved API key locally for", name)

	if p.Discovery {
		if err := cfg.LoadProvider(ctx, name, true, out); err != nil {
			fmt.Fprintln(out, "Catalog unavailable:", err)
		}
	}

	return nil
}
