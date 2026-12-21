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
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/charmbracelet/lipgloss"
)

var (
	codeKeyword = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(5))
	codeString  = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(2))
	codeNumber  = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(3))
	codeName    = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(6))
	codeRemoved = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(1))
)

func syntaxStyle(kind chroma.TokenType) lipgloss.Style {
	switch {
	case kind == chroma.GenericInserted || kind.InSubCategory(chroma.LiteralString):
		return codeString
	case kind == chroma.GenericDeleted:
		return codeRemoved
	case kind.InCategory(chroma.Keyword):
		return codeKeyword
	case kind.InSubCategory(chroma.LiteralNumber):
		return codeNumber
	case kind == chroma.NameFunction || kind == chroma.NameClass || kind == chroma.NameBuiltin || kind == chroma.GenericHeading || kind == chroma.GenericSubheading:
		return codeName
	case kind.InCategory(chroma.Comment):
		return Dim
	default:
		return lipgloss.NewStyle()
	}
}

// HighlightCode renders known languages without changing the source text.
func HighlightCode(lang, code string) string {
	return highlightCode(lang, code)
}

func highlightCode(lang, code string) string {
	code = ExpandTabs(strings.Map(Clean, code))
	// Don't guess the language or run regex lexers on large model output.
	if lang == "" || len(lang) > 40 || len(code) > 16<<10 {
		return code
	}

	lexer := lexers.Get(lang)
	if lexer == nil {
		return code
	}

	// Line-based lexers can include the final newline in a token.
	source := code + "\n"

	tokens, err := lexer.Tokenise(nil, source)
	if err != nil {
		return code
	}

	var out strings.Builder

	rest := source

	for token := tokens(); token != chroma.EOF; token = tokens() {
		// Use the original text if a lexer normalizes it.
		if !strings.HasPrefix(rest, token.Value) {
			return code
		}

		rest = rest[len(token.Value):]

		value := token.Value
		if rest == "" {
			value = strings.TrimSuffix(value, "\n")
		}

		style := syntaxStyle(token.Type)

		for i, line := range strings.Split(value, "\n") {
			if i > 0 {
				out.WriteByte('\n')
			}

			if line != "" {
				out.WriteString(style.Render(line))
			}
		}
	}

	if rest != "" {
		return code
	}

	return out.String()
}
