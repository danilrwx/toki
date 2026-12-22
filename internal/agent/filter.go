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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/danilrwx/toki/internal/agent/output"
)

// Only shorten output when a later Bash call can still read the original.
func (a *Agent) preview(command, text string) string {
	folded := output.Preview(command, text)
	if folded == text {
		return text
	}

	return a.withOriginal(text, folded)
}

// MCP results keep both ends like Bash output. The full result is saved when possible.
func (a *Agent) mcpPreview(text string) string {
	if len(text) <= 48000 {
		return text
	}

	const keep = 24000

	head := keep
	for head > 0 && !utf8.RuneStart(text[head]) {
		head--
	}

	tail := len(text) - keep
	for tail < len(text) && !utf8.RuneStart(text[tail]) {
		tail++
	}

	folded := text[:head] + fmt.Sprintf("\n[%d bytes omitted]\n", tail-head) + text[tail:]

	return a.withOriginal(text, folded)
}

func (a *Agent) withOriginal(text, folded string) string {
	if a.outputDir == "" {
		return text
	}

	file, err := os.CreateTemp(a.outputDir, "*.log")
	if err != nil {
		return text
	}

	_, writeErr := io.WriteString(file, text)
	if closeErr := file.Close(); writeErr != nil || closeErr != nil {
		return text
	}

	return folded + "\n[Original: \"$TOKI_OUTPUT/" + filepath.Base(file.Name()) + "\"]\n"
}
