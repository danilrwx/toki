// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/theme"
)

func TestAppearancePreviewAndSave(t *testing.T) {
	c := testChat(t)
	c.cfg.Paths.Themes = t.TempDir()
	c.Update(tea.WindowSizeMsg{Width: 112, Height: 32})

	key := func(k tea.KeyType) { c.Update(tea.KeyMsg{Type: k}) }
	typeText := func(text string) { c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)}) }
	find := func(query string) {
		typeText("/" + query)
		key(tea.KeyEnter)

		if len(c.look.rows()) != 1 {
			t.Fatal(query, c.View())
		}
	}

	c.message("", "```go\nreturn 1\n```")
	original := c.content
	c.setInput("draft")
	c.images = []string{"fixture"}
	c.stashDraft()
	c.setInput("/appearance")
	key(tea.KeyEnter)

	if c.look == nil || !strings.Contains(ansi.Strip(c.View()), "Preview · Demo") {
		t.Fatal(c.View())
	}

	key(tea.KeyRight)
	key(tea.KeyRight)

	if c.look.preset != "Comfort" || c.content != original || c.cfg.UI.InputBackground {
		t.Fatal("preview mutated live chat")
	}

	find("icons")
	key(tea.KeyRight)

	if strings.ContainsAny(c.View(), "🤖💬💻🤔") || !strings.Contains(c.View(), "📋 Copy") || !strings.Contains(c.View(), "✅") {
		t.Fatal(c.View())
	}

	key(tea.KeyEsc)
	key(tea.KeyEsc)

	if c.look != nil || c.editor.Value() != "draft" || len(c.images) != 1 || c.content != original {
		t.Fatal("lost draft")
	}

	data, err := os.ReadFile(c.cfg.Path)
	if err != nil || string(data) != "{}\n" {
		t.Fatal(err, string(data))
	}

	c.openAppearance()
	find("input full-width")
	key(tea.KeyLeft)
	find("input bold")
	key(tea.KeyLeft)
	find("input text color")
	key(tea.KeyEnter)
	typeText("#aa7733")
	key(tea.KeyEnter)
	find("icons")
	key(tea.KeySpace)
	find("copy button")
	key(tea.KeySpace)
	find("cost")
	key(tea.KeySpace)
	find("configure widgets")
	key(tea.KeyEnter)
	key(tea.KeySpace)
	key(tea.KeyEnter)

	if c.statuslineEdit != nil || c.look == nil {
		t.Fatal("status line did not return to editor")
	}

	key(tea.KeyCtrlS)

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || c.look != nil {
		t.Fatal(err, c.View())
	}

	a := saved.UI.Appearance
	if a.Input.Bold != "all" || a.Input.Rules != "both" || !a.Emoji || !a.HideCopy || !a.HideCost || a.Input.Text != "#aa7733" || saved.UI.Statusline.Left == nil {
		t.Fatal(saved.UI)
	}

	if len(c.buttons) != 0 || strings.Contains(c.content, "Copy") || c.editor.Value() != "draft" || len(c.images) != 1 {
		t.Fatal(c.View())
	}

	lines := strings.Split(c.editorView(), "\n")
	if len(lines) != 3 || ansi.Strip(lines[0]) != strings.Repeat("─", 112) || !strings.Contains(lines[1], "\x1b[1m") || !strings.Contains(lines[1], "38;2;170;119;51m") {
		t.Fatal(lines)
	}
}

func TestAppearanceBoundsAndMouse(t *testing.T) {
	c := testChat(t)
	c.cfg.Paths.Themes = t.TempDir()
	c.view.MouseWheelEnabled = true
	c.setInput("/settings appearance")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if c.look == nil {
		t.Fatal(c.View())
	}

	c.Update(tea.WindowSizeMsg{Width: 114, Height: 26})
	c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 37, Y: 3})

	if c.look.preset != "Compact" {
		t.Fatal(c.look.preset)
	}

	c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress, X: 10, Y: 3})

	if c.look.selected != 1 {
		t.Fatal("scroll")
	}

	for _, size := range [][2]int{{12, 5}, {28, 9}, {52, 16}, {80, 24}, {92, 7}, {128, 36}} {
		c.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})

		for _, preview := range []bool{false, true} {
			c.look.previewOnly = preview
			for _, i := range []int{0, 6, 25, len(c.look.rows()) - 1} {
				c.look.selected = i

				lines := strings.Split(c.View(), "\n")
				if len(lines) != size[1] {
					t.Fatal(size, len(lines))
				}

				for _, line := range lines {
					if ansi.StringWidth(line) > size[0] {
						t.Fatal(size, line)
					}
				}
			}
		}
	}

	c.look.applyPreset("Comfort")
	c.cfg.NoColor = true

	c.look.cfg.NoColor = true
	if strings.ContainsRune(c.View(), '\x1b') {
		t.Fatal("no color ignored")
	}

	c.look.cfg.Path = t.TempDir()
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlS})

	if c.look == nil || c.look.problem == "" || c.cfg.UI.InputBackground {
		t.Fatal("failed save applied")
	}
}

func TestAppearanceTranscriptAndHitboxes(t *testing.T) {
	c := testChat(t)
	c.view.MouseWheelEnabled = true
	c.cfg.UI.Appearance = theme.Appearance{Emoji: true, User: theme.Block{Rules: "both", Bold: "first", Marker: "┃", X: new(1)}, Reply: theme.Block{X: new(2), Y: new(1), Rules: "both"}, Code: theme.Block{Y: new(1), X: new(0), Rules: "both"}, CacheHit: true, HideCost: true}
	c.applyAppearance()

	u := agent.Usage{Input: 100, Cached: 70, CacheKnown: true, Complete: true, Output: 25, CostKnown: true, Cost: 1, Requests: 1}
	c.thread = []entry{promptEntry("one\ntwo", 0), replyEntry(agent.ReplyStats{Elapsed: time.Second, Request: u, Turn: u})}

	const raw = "```go\n\treturn 42\n```"
	c.message("", raw)

	if !strings.Contains(c.content, "70.0% cache") || strings.Contains(c.content, "$") {
		t.Fatal(c.content)
	}

	for _, width := range []int{80, 32, 55} {
		c.Update(tea.WindowSizeMsg{Width: width, Height: 40})

		lines := strings.Split(c.content, "\n")
		if ansi.StringWidth(lines[0]) != width || !strings.Contains(lines[1], "\x1b[1m") || strings.Contains(lines[2], "\x1b[1m") || !strings.Contains(ansi.Strip(lines[2]), "┃ two") {
			t.Fatal(lines[:3])
		}

		if len(c.buttons) != 1 {
			t.Fatal(c.content)
		}

		for row, b := range c.buttons {
			if ansi.Cut(ansi.Strip(lines[row]), b.Start, b.End) != "📋 Copy" {
				t.Fatal(b, lines[row])
			}

			copied := ""
			c.copyText = func(text string) error { copied = text; return nil }
			c.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: b.Start, Y: row})

			_, cmd := c.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft, X: b.Start, Y: row})
			if cmd == nil {
				t.Fatal("missed button")
			}

			cmd()

			if copied != "\treturn 42\n" {
				t.Fatal(copied)
			}
		}
	}

	c.cfg.UI.Appearance.HideStats = true
	c.cfg.UI.Appearance.HideCopy = true
	c.cfg.UI.Appearance.HideLanguage = true
	c.applyAppearance()

	if len(c.buttons) != 0 || strings.Contains(c.content, "cache") || strings.Contains(c.content, "go") || c.thread[2].text != raw || c.thread[1].reply.Turn.Cost != 1 {
		t.Fatal(c.content)
	}
}

func TestAppearanceToolDisplayAndHighlight(t *testing.T) {
	c := testChat(t)
	c.openAppearance()

	set := func(label string, step int) {
		t.Helper()

		for _, row := range c.look.rows() {
			if row.group == "Tools" && row.label == label {
				row.change(step)
				return
			}
		}

		t.Fatalf("missing Tools / %s", label)
	}
	set("Group margin", 3)
	set("Name width", 1)
	set("Show ×1", 1)
	set("Group divider", 1)
	set("Time before status", 1)
	set("Group totals", 1)

	grouped := ansi.Strip(strings.Join(c.appearancePreview("Tools", 80, 15), "\n"))
	if !strings.Contains(grouped, "  │   0.4s  ✓ Bash     git status") || !strings.Contains(grouped, "2 calls · 1.6s") {
		t.Fatal(grouped)
	}

	set("Tool display", 1)

	brief := ansi.Strip(strings.Join(c.appearancePreview("Tools", 80, 20), "\n"))
	if !strings.Contains(brief, "mcp__wiki__wiki_search") || strings.Contains(brief, `"query"`) {
		t.Fatal(brief)
	}

	set("Tool display", 1)
	set("Highlight syntax", 1)
	set("Indent size", 1)
	set("Maximum width", 1)
	set("Format commands", 1)

	if c.expanded || c.toolDetails || c.cfg.UI.Appearance.PlainTools {
		t.Fatal("preview changed live settings")
	}

	preview := strings.Join(c.appearancePreview("Tools", 80, 15), "\n")
	if !strings.Contains(ansi.Strip(preview), `"query": "empty input"`) || !strings.Contains(preview, "for file") || !strings.Contains(preview, "go test") {
		t.Fatal(preview)
	}

	c.appearanceKey(tea.KeyMsg{Type: tea.KeyCtrlS})

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || !saved.UI.ShowBash || !saved.UI.Appearance.DetailedTools || !saved.UI.Appearance.PlainTools || !c.expanded || !c.toolDetails {
		t.Fatal(saved.UI, err)
	}

	if a := saved.UI.Appearance; a.ToolMargin == nil || *a.ToolMargin != 2 || a.ToolColumn != 8 || !a.HideSingleToolCount || a.ToolDivider != "left" || !a.ToolTimeFirst || !a.ToolTotals || !a.OriginalTools || a.ToolIndent != 4 || a.ToolWidth != 120 {
		t.Fatal(a)
	}

	c.openAppearance()
	set("Tool display", 1)
	c.appearanceKey(tea.KeyMsg{Type: tea.KeyEsc})

	if !c.toolDetails || !c.cfg.UI.Appearance.DetailedTools {
		t.Fatal("cancel changed saved settings")
	}

	c.setInput("/settings bash")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	saved, err = c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || saved.UI.ShowBash || saved.UI.Appearance.DetailedTools || c.expanded || c.toolDetails {
		t.Fatal(saved.UI, err)
	}
}

func TestClickableLinksPreference(t *testing.T) {
	c := testChat(t)
	dir := c.workspace.Root

	c.cfg.Paths.Home, c.cfg.Paths.Config, c.cfg.Paths.Project, c.cfg.Paths.Cache = dir, dir, dir, dir
	if err := os.WriteFile(c.cfg.Path, []byte("models:\n  main: {id: model-primary, url: 'https://example.test'}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	c.message("", "[example](https://example.test/)")

	if !strings.Contains(c.content, "\x1b]8;;https://example.test/") {
		t.Fatalf("links should be enabled by default: %q", c.content)
	}

	c.openAppearance()

	found := false

	for _, row := range c.look.rows() {
		if row.label == "Clickable links (OSC 8)" {
			if row.value != "on" {
				t.Fatalf("unexpected default: %q", row.value)
			}

			row.change(1)

			found = true

			break
		}
	}

	if !found {
		t.Fatal("missing clickable links setting")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlS})

	if c.look != nil || strings.Contains(c.content, "\x1b]8;;") || !strings.Contains(c.content, "https://example.test/") {
		t.Fatalf("link setting not applied to existing reply: %q", c.content)
	}

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || !saved.UI.Appearance.DisableHyperlinks {
		t.Fatalf("preference not saved: %v", err)
	}

	c.cfg.UI.Appearance.DisableHyperlinks = false
	c.applyAppearance()
	c.reload()

	if !c.cfg.UI.Appearance.DisableHyperlinks || strings.Contains(c.content, "\x1b]8;;") {
		t.Fatal("reload did not restore preference")
	}
}

func TestNoColorKeepsLinkDestination(t *testing.T) {
	c := testChat(t)
	c.cfg.NoColor = true
	c.applyAppearance()
	c.message("", "[Example](https://example.test/)")

	if view := c.View(); strings.ContainsRune(view, '\x1b') || !strings.Contains(view, "https://example.test/") {
		t.Fatalf("missing link destination in no-color mode: %q", view)
	}
}

func TestLinkDisplayPreferences(t *testing.T) {
	c := testChat(t)
	c.message("", "[Example](https://example.test/)")
	c.openAppearance()

	for _, label := range []string{"Blue link text", "Show link addresses"} {
		found := false

		for _, row := range c.look.rows() {
			if row.label == label {
				row.change(1)

				found = true

				break
			}
		}

		if !found {
			t.Fatalf("missing %q", label)
		}
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlS})

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || !saved.UI.Appearance.PlainLinks || !saved.UI.Appearance.ShowLinkURL {
		t.Fatalf("preferences not saved: %v", err)
	}

	if !strings.Contains(c.content, "\x1b]8;;https://example.test/") || !strings.Contains(ansi.Strip(c.content), "(https://example.test/)") {
		t.Fatalf("preferences not applied to existing reply: %q", c.content)
	}
}

func TestReplyGuttersWithCodeRules(t *testing.T) {
	c := testChat(t)
	c.appearance.Code.Rules = "both"
	c.message("", strings.Repeat("界", 80)+"\n\n```go\nhello\n```")

	lines := strings.Split(ansi.Strip(c.content), "\n")
	if !strings.HasPrefix(lines[0], "  界") {
		t.Fatal(lines)
	}

	for _, line := range lines {
		if ansi.StringWidth(line) > c.view.Width-2 {
			t.Fatal(line)
		}
	}
}
