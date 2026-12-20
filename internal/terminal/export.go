// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"bufio"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/danilrwx/toki/internal/agent"
)

// Export creates private files exclusively. Never truncate an existing path,
// including a symlink placed in the project by another process.
func Export(s *agent.Session, format, mode, path string, out io.Writer) error {
	if format != "markdown" && format != "html" {
		return errors.New("format must be markdown or html")
	}

	if mode != "conversation" && mode != "commands" && mode != "full" {
		return errors.New("mode must be conversation, commands or full")
	}

	if path == "" {
		return writeExport(s, format, mode, out)
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	err = errors.Join(writeExport(s, format, mode, f), f.Close())
	if err != nil {
		_ = os.Remove(path)
	}

	return err
}

const exportPage = `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'"><title>Toki conversation</title><style>
:root{color-scheme:light dark}body{max-width:56rem;margin:auto;padding:2rem;font:16px/1.6 system-ui}pre{white-space:pre-wrap;overflow-wrap:anywhere}code{display:block;background:#8882;padding:1rem}b{color:light-dark(#734297,#d8afff)}i{color:light-dark(#246635,#8dd998)}summary,button{cursor:pointer}button{float:right}h2{border-top:1px solid #8886;padding-top:1rem}</style><body><h1>Toki</h1>`

func writeExport(s *agent.Session, format, mode string, out io.Writer) error {
	w := bufio.NewWriter(out)

	web := format == "html"
	if web {
		fmt.Fprintln(w, exportPage)
	}

	prompts := 0

	var links strings.Builder

	s.WalkTranscript(mode == "full", func(e agent.Entry) bool {
		title := map[agent.EntryKind]string{agent.UserEntry: "User", agent.AnswerEntry: "Assistant", agent.CommandEntry: "Command", agent.ResultEntry: "Tool result", agent.ShellEntry: "Local Bash"}[e.Kind]

		tool := e.Kind != agent.UserEntry && e.Kind != agent.AnswerEntry
		if title == "" || tool && mode == "conversation" || e.Kind == agent.ShellEntry && mode != "full" {
			return true
		}

		text := strings.Map(Clean, e.Text)
		if n := len(e.Images); n > 0 {
			text += fmt.Sprintf("\n[%d images omitted]", n)
		}

		if !web {
			fmt.Fprintf(w, "### %s\n\n%s\n\n", title, text)
			return true
		}

		if tool {
			fmt.Fprintf(w, "<details><summary>%s</summary><pre>%s</pre></details>", title, html.EscapeString(text))
			return true
		}

		if e.Kind == agent.UserEntry {
			prompts++
			fmt.Fprintf(w, `<a id="p%d"></a>`, prompts)
			fmt.Fprintf(&links, `<a href="#p%d">%d</a> `, prompts, prompts)
		}

		fmt.Fprintf(w, "<h2>%s</h2><pre>%s</pre>", title, exportText(text))

		if e.Reply != nil && e.Reply.Turn.Complete {
			u := e.Reply.Turn
			fmt.Fprintf(w, "<small>%d input · %d output · %d requests</small>", u.Input, u.Output, u.Requests)
		}

		return true
	})

	if web {
		fmt.Fprintf(w, `<nav>Prompts: %s</nav><script>document.body.prepend(document.querySelector('nav'));for(const code of document.querySelectorAll('code')){const b=document.createElement('button');b.textContent='Copy';b.onclick=()=>navigator.clipboard.writeText(code.textContent);code.before(b)}</script></body></html>`, links.String())
	}

	return w.Flush()
}

func exportText(text string) string {
	var b strings.Builder

	for {
		before, rest, found := strings.Cut(text, "```")
		b.WriteString(html.EscapeString(before))

		if !found {
			break
		}

		lang, rest, newline := strings.Cut(rest, "\n")

		code, after, closed := strings.Cut(rest, "```")
		if !newline || !closed {
			b.WriteString("```")
			b.WriteString(html.EscapeString(text[len(before)+3:]))

			break
		}

		b.WriteString("<code>")
		b.WriteString(exportCode(lang, code))
		b.WriteString("</code>")

		text = after
	}

	return b.String()
}

func exportCode(lang, code string) string {
	if lang == "" || len(lang) > 40 || len(code) > 16<<10 {
		return html.EscapeString(code)
	}

	lexer := lexers.Get(lang)
	if lexer == nil {
		return html.EscapeString(code)
	}

	next, err := lexer.Tokenise(nil, code)
	if err != nil {
		return html.EscapeString(code)
	}

	var b strings.Builder

	for tok := next(); tok != chroma.EOF; tok = next() {
		v := html.EscapeString(tok.Value)
		switch {
		case tok.Type.InCategory(chroma.Keyword):
			v = "<b>" + v + "</b>"
		case tok.Type.InSubCategory(chroma.LiteralString):
			v = "<i>" + v + "</i>"
		}

		b.WriteString(v)
	}

	return b.String()
}
