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
	"io"
	"os"
	"os/exec"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
)

type editedDraft struct {
	text string
	err  error
}

func (c *chat) externalEditor() tea.Cmd {
	edit := c.edit
	if edit == nil {
		edit = launchEditor
	}

	return edit(c.ctx, c.expand(c.editor.Value()))
}

func launchEditor(ctx context.Context, text string) tea.Cmd {
	name := os.Getenv("VISUAL")
	if name == "" {
		name = os.Getenv("EDITOR")
	}

	args := strings.Fields(name)
	if len(args) == 0 {
		return func() tea.Msg { return editedDraft{err: errors.New("set VISUAL or EDITOR first")} }
	}

	file, err := os.CreateTemp("", "tk-prompt-*.md")
	if err != nil {
		return func() tea.Msg { return editedDraft{err: err} }
	}

	path := file.Name()

	_, err = io.WriteString(file, text)
	if err = errors.Join(err, file.Close()); err != nil {
		_ = os.Remove(path)

		return func() tea.Msg { return editedDraft{err: err} }
	}

	return tea.ExecProcess(exec.CommandContext(ctx, args[0], append(args[1:], path)...), func(err error) tea.Msg { return readDraft(path, err) })
}

func readDraft(path string, err error) editedDraft {
	defer func() { _ = os.Remove(path) }()

	if err != nil {
		return editedDraft{err: err}
	}

	f, err := os.Open(path)
	if err != nil {
		return editedDraft{err: err}
	}

	defer func() { _ = f.Close() }()

	const limit = 1 << 20

	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return editedDraft{err: err}
	}

	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if len(data) > limit || !utf8.Valid(data) || strings.ContainsRune(text, 0) || strings.Count(text, "\n") >= 10000 {
		return editedDraft{err: errors.New("expected UTF-8 draft up to 1 MiB and 10000 lines")}
	}

	return editedDraft{text: strings.TrimSuffix(text, "\n")}
}
