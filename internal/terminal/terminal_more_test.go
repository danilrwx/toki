// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/theme"
)

func palette() *theme.Palette {
	var p theme.Palette
	for i := range p {
		p[i] = "#010203"
	}

	return &p
}

func TestMarkdownRenderNodes(t *testing.T) {
	src := "# Heading\n\n" +
		"*em* **strong** ~~del~~ `code span`\n\n" +
		"[label](https://example.test/x) ![alt](https://example.test/i.png) <https://auto.example> <b>raw</b>\n\n" +
		"```go\npackage main\n```\n\n" +
		"    indented code\n\n" +
		"---\n\n> quoted\n> lines\n\n" +
		"- one\n- two\n\n1. first\n2. second\n\n- [x] done\n- [ ] todo\n\n" +
		"| A | B |\n|---|---|\n| 1 | 2 |\n\n" +
		"Term &amp; entity &lt;tag&gt;\n\n<div>block</div>\n"

	out := Markdown(src, 80)
	for _, want := range []string{"Heading", "em", "strong", "del", "code span", "label", "https://example.test/x", "auto.example", "raw", "package main", "indented code", "─", "│ quoted", "• one", "1. first", "[x] done", "A", "entity", "block"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}

	if strings.Contains(out, "\x1b]8;;") {
		t.Fatal("Markdown emitted a terminal hyperlink")
	}

	narrow := Markdown("| Very wide header | Another wide header |\n|---|---|\n| one | two |\n", 24)
	if !strings.Contains(narrow, "Very wide header: one") || !strings.Contains(narrow, "Another wide header: two") {
		t.Fatalf("narrow table not compacted:\n%s", narrow)
	}

	if got := Markdown("", 0); got != "" {
		t.Fatal(got)
	}

	if got := Markdown("a\x00b", 10); strings.ContainsRune(got, 0) {
		t.Fatal("control characters not removed")
	}
}

func TestBashSummary(t *testing.T) {
	calls := []string{
		`$ "cat file.txt"`,
		`$ "cat file.txt"`,
		`$ "rg needle dir"`,
		`$ "rg needle"`,
		`$ "git status"`,
		`$ "go -version"`,
		`$ "make test"`,
		`$ "echo one two; rm x"`,
		`$ "single"`,
		`$ "sed -i pat file"`,
		`not quoted`,
		`$ "grep needle file"`,
	}

	got := BashSummary(calls)
	for _, want := range []string{"cat file.txt", "rg dir", "git status", "make test", "sed file", "grep file"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}

	for _, bad := range []string{"echo one", "single", "go -version"} {
		if strings.Contains(got, bad) {
			t.Fatalf("unsafe or incomplete command summarized: %q", got)
		}
	}

	if BashSummary(nil) != "" || BashSummary([]string{`$ "cat x"`}) != " · cat x" {
		t.Fatal("wrong summary")
	}
}

func TestSurfaceAndColors(t *testing.T) {
	p := palette()
	if ColorSample("", p) != "■\x1b[39m" {
		t.Fatal(ColorSample("", p))
	}

	if ColorSample("base0A", p) == "" || ColorSample("base0A", nil) != "■\x1b[39m" {
		t.Fatal("named color without palette should stay unstyled")
	}

	if got := ColorSample("#aabbcc", nil); !strings.Contains(got, "170;187;204") {
		t.Fatal(got)
	}

	if got := surfaceColor("base0B", p, true); !strings.Contains(got, "\x1b[48;2;") {
		t.Fatal(got)
	}

	x, y := 2, 1
	b := theme.Block{X: &x, Y: &y, Rules: "both", Bold: "first", Marker: "none", Text: "base05", Fill: "base01"}

	s := NewSurface(b, 20, p, true, "┃")
	if s.Left != 2 || s.Right != 2 || s.Pad != 1 || !s.Top || !s.Bottom || s.Marker != "" || s.Bold != "first" {
		t.Fatalf("surface fields wrong: %+v", s)
	}

	if s.Inner() <= 0 || s.ExtraRows() != 4 || !strings.Contains(s.Rule(), "─") {
		t.Fatal("surface geometry wrong")
	}

	if !strings.Contains(s.Frame([]string{"one", "two"}), "one") || !strings.Contains(s.Frame([]string{"one"}), "─") {
		t.Fatal("frame missing content or rule")
	}

	if !strings.Contains(s.Style("\x1b[0mtext\x1b[49m", 0), "\x1b[48;2;") {
		t.Fatal("background not reapplied")
	}

	if got := NewSurface(theme.Block{Bold: "all", Fill: "base01"}, 10, p, true, "x").Style("hi", 0); !strings.Contains(got, "\x1b[1m") {
		t.Fatal("bold all missing")
	}

	if got := NewSurface(theme.Block{Fill: "base01"}, 10, p, true, "").Style("hi", 1); !strings.Contains(got, "\x1b[48;2;") {
		t.Fatal("background missing")
	}

	marker := NewSurface(theme.Block{}, 20, nil, false, "┃")
	if marker.Prefix(0) != "┃ " || marker.Prefix(1) != "┃ " {
		t.Fatal(marker.Prefix(0), marker.Prefix(1))
	}

	other := NewSurface(theme.Block{}, 20, nil, false, ">")
	if other.Prefix(0) != "> " || other.Prefix(1) != "  " {
		t.Fatal(other.Prefix(0), other.Prefix(1))
	}

	if veryNarrow := NewSurface(theme.Block{}, 2, nil, false, ">>"); veryNarrow.Marker != "" {
		t.Fatal("marker survived narrow surface")
	}

	if noShade := NewSurface(theme.Block{Fill: "base01"}, 20, p, false, ""); noShade.Left != 0 || noShade.bg != "" {
		t.Fatal("shade disabled still styled")
	}

	if themed := NewSurface(theme.Block{Fill: ""}, 20, p, true, ""); themed.bg == "" {
		t.Fatal("theme background not applied when shade enabled")
	}
}

func TestThemeRenderingEdges(t *testing.T) {
	p := *palette()
	p[5] = "#ffffff"
	screen := "\x1b[31mred\x1b[0m\x1b[91mbright\x1b[49mbg\x1b[101mbg\x1b[38;5;2mindexed\x1b[38;5;200mextended\x1b[38;2;1;2;3mtrue\x1b[999munknown\x1b[zzmbad"

	out := RenderTheme(p, screen, 10, false)
	if !strings.Contains(out, "red") || !strings.Contains(out, "unknown") || !strings.Contains(out, "\x1b[38;5;200m") {
		t.Fatalf("unexpected render: %q", out)
	}

	plain := RenderTheme(p, "hi", 5, true)
	if !strings.Contains(plain, "\x1b[49m") || !strings.Contains(plain, "  ") {
		t.Fatal(plain)
	}
}

func TestUsageFormatting(t *testing.T) {
	if got := UsageReport(agent.Usage{}, agent.Usage{}); got != "No usage reported yet" {
		t.Fatal(got)
	}

	incomplete := agent.Usage{Requests: 2}
	if got := UsageReport(incomplete, incomplete); !strings.Contains(got, "incomplete") {
		t.Fatal(got)
	}

	u := agent.Usage{Requests: 3, Input: 1000, Output: 200, Cached: 400, CacheWrite: 50, Complete: true, CacheKnown: true, CostKnown: true, Cost: 0.123, ReferenceCost: true}
	u.Standard = agent.TierUsage{Requests: 2, CostKnown: true, Cost: 0.5}
	u.Extended = agent.TierUsage{Requests: 1, CostKnown: true, Cost: 0.6}

	got := UsageReport(u, u)
	for _, want := range []string{"Last turn", "Session", "Cache read 400", "fresh input 600", "cache write 50", "reference rates", "$0.123000", "Standard", "Extended"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}

	if got := UsageReport(agent.Usage{Requests: 1, Complete: true}, agent.Usage{}); !strings.Contains(got, "Cache —") || strings.Contains(got, "reference") {
		t.Fatal(got)
	}

	if got := UsageReport(agent.Usage{Requests: 1, Complete: true, CacheKnown: true, Input: 10, Cached: 5, CacheWrite: 1}, agent.Usage{}); !strings.Contains(got, "cache write 1") || !strings.Contains(got, "50.0%") {
		t.Fatal(got)
	}

	if StatusNumber(0) != "0" || StatusNumber(1234) != "1,234" || StatusNumber(1234567) != "1,234,567" {
		t.Fatal(StatusNumber(1234567))
	}

	if TokenCount(999) != "999" || TokenCount(1500) != "1.5K" || TokenCount(1000000) != "1M" || TokenCount(1500000000) != "1.5B" {
		t.Fatal(TokenCount(1500), TokenCount(1000000))
	}

	zero := UsageCell(agent.Usage{}, "Total")
	if zero != "—" {
		t.Fatal(zero)
	}

	known := agent.Usage{Requests: 1, Input: 1000, Output: 200, Cached: 300, CacheWrite: 100, Complete: true, CacheKnown: true, CostKnown: true, Cost: .12}
	for key, want := range map[string]string{"Requests": "1", "Input": "1K", "Output": "200", "Total": "1.2K", "Est. cost": "~$0.120000", "  Uncached": "600", "  Cache read": "300", "  Cache write": "100", "Without reads": "900"} {
		if got := UsageCell(known, key); got != want {
			t.Fatalf("%s = %q want %q", key, got, want)
		}
	}

	if UsageCell(known, "Other") != "—" {
		t.Fatal("unknown key")
	}

	unknown := agent.Usage{Requests: 1, Complete: true}
	if UsageCell(unknown, "  Uncached") != "—" || UsageCell(agent.Usage{Requests: 1}, "Input") != "—" {
		t.Fatal("unknown cache or incomplete usage reported numbers")
	}

	if TierCount(agent.TierUsage{}) != "—" || TierCount(agent.TierUsage{Requests: 1, Input: 2000}) != "2K" || TierCell(agent.TierUsage{}) != "—" || !strings.Contains(TierCell(agent.TierUsage{Requests: 1, CostKnown: true, Cost: 1}), "~$1.0000") {
		t.Fatal("tier formatting wrong")
	}

	if got := CompactionLabel(agent.Compaction{Summary: true, Before: 1000, After: 500}); !strings.Contains(got, "Context summarized") {
		t.Fatal(got)
	}

	if got := CompactionLabel(agent.Compaction{Before: 1000, After: 1000}); !strings.Contains(got, "unknown") {
		t.Fatal(got)
	}

	if got := CompactionLabel(agent.Compaction{Before: 3000, After: 1000, Items: 2}); !strings.Contains(got, "2 items") {
		t.Fatal(got)
	}
}

func TestActivityLines(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	activity := agent.Activity{
		Sessions: 2, Projects: 1, Undated: 3, Skipped: 1, Refreshes: 4,
		Days:   map[string]agent.Usage{now.AddDate(0, 0, -1).Format(time.DateOnly): {Requests: 2}},
		Total:  agent.Usage{Requests: 10, Input: 1000, Output: 200, Cached: 400, CacheWrite: 50, Complete: true, CacheKnown: true, CostKnown: true, Cost: 0.5},
		Models: map[string]agent.Usage{"m": {Requests: 10, Input: 1000, Output: 200, Cached: 400, Complete: true, CacheKnown: true, CostKnown: true, Cost: 0.5}},
	}
	lines := Period{ID: "week", Label: "7 days", Days: 7}.ActivityLines(100, activity, now, true, true)

	text := strings.Join(lines, "\n")
	for _, want := range []string{"All projects", "7 days", "2 sessions", "older requests without dates · excluded", "Skipped 1", "Requests per day", "keepalives", "Cache", "reuse", "Input", "Writes", "Estimate", "m"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}

	all := Period{ID: "all", Label: "All time"}.ActivityLines(100, activity, now, false, false)
	if !strings.Contains(strings.Join(all, "\n"), "included") || !strings.Contains(strings.Join(all, "\n"), "This project") {
		t.Fatal(all)
	}

	empty := Period{ID: "today", Label: "Today", Days: 1}.ActivityLines(20, agent.Activity{Total: agent.Usage{}}, now, false, true)
	if !strings.Contains(strings.Join(empty, "\n"), "No requests recorded") {
		t.Fatal(empty)
	}

	if PeriodIndex("week") != 1 || PeriodIndex("bad") != -1 {
		t.Fatal("period lookup")
	}
}

func TestRequestErrorGuidanceAndSelection(t *testing.T) {
	hints := map[agent.IssueKind]string{
		agent.ModelChanged: "/model", agent.SummaryTooLarge: "/archive", agent.ContextFull: "/context compact",
		agent.ExtendedDisabled: "/compact", agent.ContextSuspected: "/context", agent.RateLimited: "/status",
		agent.LoginRequired: "/login", agent.RetentionRejected: "cache.retention", agent.KeepaliveRejected: "cache.keepalive",
	}
	for kind, hint := range hints {
		issue := agent.RequestIssue{Kind: kind, Detail: "detail"}

		got := RequestError(issue)
		if !errors.Is(got, issue) || !strings.Contains(got.Error(), hint) {
			t.Fatalf("kind %d: %q", kind, got)
		}
	}

	provider := agent.RequestIssue{Kind: agent.LoginRequired, Provider: "work", Detail: "login"}
	if got := RequestError(provider); !strings.Contains(got.Error(), "/login work") {
		t.Fatal(got)
	}

	if got := RequestError(agent.RequestIssue{Kind: agent.IssueKind(255), Detail: "x"}); got.Error() != "x" {
		t.Fatal(got)
	}

	if got := SelectionWarning(errors.New("bad\x00state")); !strings.Contains(got, "could not update the active chat") || strings.ContainsRune(got, 0) {
		t.Fatal(got)
	}
}

func TestExportTextAndCode(t *testing.T) {
	if got := exportText("a & b"); got != "a &amp; b" {
		t.Fatal(got)
	}

	if got := exportText("```\nunclosed"); !strings.Contains(got, "```") {
		t.Fatal(got)
	}

	if got := exportText("```go\nfmt.Println(\"x\")\n```\nafter"); !strings.Contains(got, "<code>") || !strings.Contains(got, "after") {
		t.Fatal(got)
	}

	if got := exportText("a```go\nx\n```b"); !strings.Contains(got, "a") {
		t.Fatal(got)
	}

	if got := exportCode("", "x"); got != "x" {
		t.Fatal(got)
	}

	if got := exportCode(strings.Repeat("x", 41), "code"); got != "code" {
		t.Fatal(got)
	}

	if got := exportCode("unknown-lang-xyz", "code"); got != "code" {
		t.Fatal(got)
	}

	if got := exportCode("go", strings.Repeat("a", 17<<10)); len(got) > 20<<10 || strings.Contains(got, "<b>") {
		t.Fatal("oversized code highlighted")
	}

	if got := exportCode("go", "package main\nvar x = \"s\"\n"); !strings.Contains(got, "<b>") || !strings.Contains(got, "<i>") {
		t.Fatal(got)
	}
}

func TestExportModesAndHtml(t *testing.T) {
	var s agent.Session

	raw := `{"messages":[{"role":"user","content":"question","images":["x"]},{"role":"assistant","content":"answer\n\n` + "```go\\npackage main\\n```" + `","local_reply_stats":{"elapsed":1,"turn":{"requests":2,"input":10,"output":5,"complete":true}}},{"role":"tool","tool_call_id":"a","content":"SECRET-RESULT"},{"role":"assistant","calls":[{"id":"b","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo hi\"}"}}],"content":""},{"role":"tool","tool_call_id":"b","content":"exit 0\nhi"}]}`
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := Export(&s, "html", "full", "", &buf); err != nil {
		t.Fatal(err)
	}

	out := buf.String()

	for _, want := range []string{"Toki", "question", "images omitted", "answer", "<code>", "SECRET-RESULT", "input · 5 output", "Copy", "Prompts: 1"} {
		_ = want
	}

	for _, want := range []string{"Toki", "question", "[1 images omitted]", "answer", "<code>", "SECRET-RESULT", "10 input", "Copy", "Prompts"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in HTML:\n%s", want, out)
		}
	}

	if strings.Contains(out, "<script>alert") {
		t.Fatal("unsafe HTML")
	}

	for _, tc := range []struct{ format, mode string }{
		{"pdf", "conversation"}, {"html", "bad"},
	} {
		if err := Export(&s, tc.format, tc.mode, "", io.Discard); err == nil {
			t.Fatal("invalid export accepted")
		}
	}

	var md bytes.Buffer
	if err := Export(&s, "markdown", "full", "", &md); err != nil || !strings.Contains(md.String(), "Tool result") || !strings.Contains(md.String(), "images omitted") {
		t.Fatal(err, md.String())
	}

	missing := filepath.Join(t.TempDir(), "missing", "chat.md")
	if err := Export(&s, "markdown", "commands", missing, io.Discard); err == nil {
		t.Fatal("export wrote into missing directory")
	}
}

func TestBrowserSelectionAndZeroOpener(t *testing.T) {
	if Browser(io.Discard) != nil {
		t.Fatal("non-terminal writer received browser opener")
	}

	t.Setenv("BROWSER", "0")
	openBrowser(t.Context(), "https://fixture.invalid")

	file, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = file.Close() }()

	if Browser(file) != nil {
		// A regular file is not a terminal, must remain nil.
		t.Fatal("regular file received browser opener")
	}
}
