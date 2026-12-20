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
	"slices"
	"strings"

	"github.com/danilrwx/toki/internal/config"
)

func catalog(ctx context.Context, cfg config.File, args []string, out, log io.Writer) error {
	if args[0] == "providers" {
		if len(args) != 1 {
			return errors.New("usage: tk providers")
		}

		if len(cfg.Providers) == 0 {
			fmt.Fprintln(log, "No named providers. Use tk models for legacy entries or add providers: to your config.")
		}

		for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
			p := cfg.Providers[name]
			fmt.Fprintln(out, strings.TrimSpace(fmt.Sprintf("%s\t%s\t%s\t%s", name, p.API, p.Auth, p.Status(name))))
		}

		return nil
	}

	refresh := args[len(args)-1] == "--refresh"
	if refresh {
		args = args[:len(args)-1]
	}

	if len(args) > 2 || refresh && len(args) != 2 {
		return errors.New("usage: tk models [provider [--refresh]]")
	}

	name := ""

	if len(args) == 1 {
		cfg.LoadCatalogs()
	} else {
		name = args[1]

		if err := cfg.LoadProvider(ctx, name, refresh, log); err != nil {
			return err
		}
	}

	for _, alias := range slices.Sorted(maps.Keys(cfg.Models)) {
		m := cfg.Models[alias]
		if m.ID == "YOUR_MODEL_ID" || name != "" && m.Provider != name {
			continue
		}

		target := m.ID
		if m.Provider != "" {
			target = m.Provider + "/" + m.ID
		}

		if target == alias {
			fmt.Fprintln(out, alias)
		} else {
			fmt.Fprintf(out, "%s\t%s\n", alias, target)
		}
	}

	return nil
}
