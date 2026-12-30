// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/theme"
)

// The editor stages a value copy. Padding and notification pointers are
// replaced, never written through: Esc must also discard those changes.
type appearanceEditor struct {
	profiles                        bool
	cfg                             config.File
	palettes                        map[string]*theme.Palette
	themes                          []string
	selected, scroll                int
	preset, query, hex, problem     string
	searching, previewOnly, current bool
}

type appearanceRow struct {
	group, label, value string
	change              func(int)
	color               *string
}

func (c *chat) openAppearance() {
	if c.cancel != nil {
		return
	}

	e := &appearanceEditor{cfg: c.cfg, palettes: theme.Available(c.cfg.Paths.ThemeDir()), preset: "Custom"}

	e.themes = slices.Sorted(maps.Keys(e.palettes))
	for _, name := range presets {
		sample := *e
		sample.applyPreset(name)

		if reflect.DeepEqual(sample.cfg.UI, e.cfg.UI) {
			e.preset = name
			break
		}
	}

	c.look = e
}

var presets = []string{"Toki", "Compact", "Comfort", "Developer", "Zen"}

func (e *appearanceEditor) applyPreset(name string) {
	u := &e.cfg.UI
	u.Appearance = theme.Appearance{}
	a := &u.Appearance
	u.CodeBackground, u.PromptBackground, u.InputBackground, u.ShowBash = false, false, false, false

	switch name {
	case "Zen":
		a.Input.Marker = "›"
		a.User.Marker = "none"
		a.User.Bold = "first"
		a.Code.Marker = "none"
		a.HideCopy, a.HideLanguage, a.HideStats, a.HideStatus = true, true, true, true
		a.HideCacheAlerts, a.HideRefresh, a.HideDraft, a.HideResume = true, true, true, true
		a.Static, a.HidePhrases, a.HideLiveTokens, a.HideToolTime = true, true, true, true
	case "Compact":
		a.HideCost, a.HideLanguage, a.HidePhrases = true, true, true
		a.Input.Marker = "›"
		a.User.Marker = "›"
		a.Code.Y = new(0)
		u.CodeBackground = true
	case "Comfort":
		u.CodeBackground, u.PromptBackground, u.InputBackground = true, true, true
		a.Input = theme.Block{Marker: "›", X: new(2), Y: new(1), Rules: "top"}
		a.User = theme.Block{Marker: "›", X: new(2), Y: new(1), Bold: "first"}
		a.HideCost, a.HideFresh = true, true
	case "Developer":
		u.ShowBash, u.CodeBackground, a.CacheHit = true, true, true
		a.Input.Rules = "both"
		a.User.Rules = "top"
	}

	e.preset = name
}

func cycle(values []string, current string, step int) string {
	i := slices.Index(values, current)
	if step == 0 || i < 0 {
		return values[0]
	}

	return values[(i+step+len(values))%len(values)]
}

func (e *appearanceEditor) rows() []appearanceRow {
	if e.profiles {
		return e.profileRows()
	}

	var rows []appearanceRow

	u := &e.cfg.UI
	a := &u.Appearance
	group := "General"
	add := func(label, value string, change func(int)) {
		rows = append(rows, appearanceRow{group: group, label: label, value: value, change: change})
	}
	toggle := func(label string, p *bool, invert bool) {
		add(label, onOff(*p != invert), func(step int) {
			if step == 0 {
				*p = false
			} else {
				*p = !*p
			}
		})
	}
	pick := func(label string, p *string, values []string) {
		add(label, cmp.Or(*p, "auto"), func(step int) { *p = cycle(values, *p, step) })
	}
	color := func(label string, p *string) { pick(label, p, theme.Colors); rows[len(rows)-1].color = p }
	pad := func(label string, p **int, limit int) {
		value := "auto"

		n := -1
		if *p != nil {
			n = **p
			value = strconv.Itoa(n)
		}

		add(label, value, func(step int) {
			next := (n+1+step+limit+2)%(limit+2) - 1
			if step == 0 || next < 0 {
				*p = nil
			} else {
				*p = new(next)
			}
		})
	}
	block := func(name string, b *theme.Block, shade *bool) {
		group = name

		toggle("Background", shade, false)
		color("Fill color", &b.Fill)
		color("Text color", &b.Text)
		pick("Left marker", &b.Marker, theme.Markers)
		pick("Full-width lines", &b.Rules, theme.Rules)
		pick("Bold", &b.Bold, theme.Weights)
		pad("Horizontal padding", &b.X, 8)
		pad("Vertical padding", &b.Y, 3)
	}

	add("Preset", e.preset, func(step int) {
		e.applyPreset(cycle(presets, e.preset, step))
	})
	add("Theme", cmp.Or(u.Theme, "ansi"), func(step int) {
		u.Theme = cycle(e.themes, cmp.Or(u.Theme, "ansi"), step)
		if step == 0 {
			u.Theme = "ansi"
		}

		e.cfg.Palette = e.palettes[u.Theme]
	})
	toggle("Colors", &a.Monochrome, true)
	toggle("Transparent", &u.TransparentBackground, false)

	icons := "Symbols"
	if a.Emoji {
		icons = "Emoji"
	}

	add("Icons", icons, func(step int) { a.Emoji = step != 0 && !a.Emoji })
	block("Input", &a.Input, &u.InputBackground)
	add("Maximum lines", strconv.Itoa(cmp.Or(a.MaxLines, 6)), func(step int) {
		a.MaxLines = (cmp.Or(a.MaxLines, 6)+step+11)%12 + 1
		if step == 0 {
			a.MaxLines = 0
		}
	})
	block("My messages", &a.User, &u.PromptBackground)
	block("Agent replies", &a.Reply, &a.ReplyBackground)
	toggle("Clickable links (OSC 8)", &a.DisableHyperlinks, true)
	toggle("Blue link text", &a.PlainLinks, true)
	toggle("Show link addresses", &a.ShowLinkURL, false)
	block("Code blocks", &a.Code, &u.CodeBackground)
	toggle("Highlight syntax", &a.PlainCode, true)
	toggle("Language label", &a.HideLanguage, true)
	toggle("Copy button", &a.HideCopy, true)

	group = "Tools"

	mode := "grouped"
	if u.ShowBash {
		mode = "brief"
		if a.DetailedTools {
			mode = "detailed"
		}
	}

	add("Tool display", mode, func(step int) {
		next := cycle([]string{"grouped", "brief", "detailed"}, mode, step)
		u.ShowBash, a.DetailedTools = next != "grouped", next == "detailed"
	})

	format := "smart"
	if a.OriginalTools {
		format = "original"
	}

	add("Format commands", format, func(step int) { a.OriginalTools = step != 0 && !a.OriginalTools })
	toggle("Highlight syntax", &a.PlainTools, true)

	number := func(label string, p *int, values []int) {
		i := max(0, slices.Index(values, *p))
		add(label, strconv.Itoa(values[i]), func(step int) {
			*p = values[(i+step+len(values))%len(values)]
			if step == 0 || *p == values[0] {
				*p = 0
			}
		})
	}
	number("Indent size", &a.ToolIndent, []int{2, 4, 8})
	number("Maximum width", &a.ToolWidth, []int{100, 120, 160, 80})
	pick("Left marker", &a.ToolMarker, theme.Markers)
	toggle("Execution time", &a.HideToolTime, true)
	pad("Group margin", &a.ToolMargin, 8)

	nameWidth := "Compact"

	switch a.ToolColumn {
	case 0:
	case 1:
		nameWidth = "Auto"
	default:
		nameWidth = strconv.Itoa(a.ToolColumn)
	}

	add("Name width", nameWidth, func(step int) {
		values := []int{0, 8, 10, 12, 4, 6, 1}
		i := max(0, slices.Index(values, a.ToolColumn))
		a.ToolColumn = values[(i+step+len(values))%len(values)]
	})
	toggle("Show ×1", &a.HideSingleToolCount, true)
	add("Group divider", cmp.Or(a.ToolDivider, "middle"), func(step int) { a.ToolDivider = cycle(theme.ToolDividers, a.ToolDivider, step) })
	toggle("Time before status", &a.ToolTimeFirst, false)
	toggle("Group totals", &a.ToolTotals, false)

	group = "Turn stats"

	toggle("Show stats", &a.HideStats, true)
	toggle("Duration", &a.HideDuration, true)
	toggle("Input tokens", &a.HideInput, true)
	toggle("Fresh / total", &a.HideFresh, true)
	toggle("Output tokens", &a.HideOutput, true)
	toggle("Cache hit rate", &a.CacheHit, false)
	toggle("Cost", &a.HideCost, true)

	group = "Activity"

	toggle("Animation", &a.Static, true)
	toggle("Random phrases", &a.HidePhrases, true)
	toggle("Live tokens", &a.HideLiveTokens, true)

	group = "Notifications"

	toggle("Cache alerts", &a.HideCacheAlerts, true)
	toggle("Cache refresh", &a.HideRefresh, true)
	toggle("Draft restored", &a.HideDraft, true)

	enabled := u.Notifications.Enabled == nil || *u.Notifications.Enabled
	add("Desktop notifications", onOff(enabled), func(step int) {
		if step == 0 {
			u.Notifications.Enabled = nil
		} else {
			u.Notifications.Enabled = new(!enabled)
		}
	})
	toggle("Chat resumed", &a.HideResume, true)

	group = "Status line"

	toggle("Visible", &a.HideStatus, true)
	add("Configure widgets", "→", nil)

	if e.query != "" {
		q := strings.ToLower(e.query)
		rows = slices.DeleteFunc(rows, func(row appearanceRow) bool { return !strings.Contains(strings.ToLower(row.group+" "+row.label), q) })
	}

	return rows
}

func (e *appearanceEditor) move(rows []appearanceRow, step int) {
	if len(rows) == 0 {
		return
	}

	e.selected = (e.selected + len(rows) + step) % len(rows)
	e.scroll = 0
}

func (c *chat) changeAppearance(row appearanceRow, step int) {
	e := c.look

	if row.change == nil {
		if step == 0 {
			e.cfg.UI.Statusline.Left, e.cfg.UI.Statusline.Right = nil, nil
		} else {
			c.statuslineEdit = newStatuslineEditor(e.cfg.UI.Statusline)
		}

		return
	}

	row.change(step)

	e.scroll = 0
	if row.label != "Preset" && row.label != "Theme" && row.label != "Transparent" {
		e.preset = "Custom"
	}
}

func (c *chat) appearanceKey(k tea.KeyMsg) tea.Cmd {
	e := c.look
	e.problem = ""
	rows := e.rows()

	key := k.String()
	if key == "ctrl+c" {
		c.look = nil
		return nil
	}

	if e.profiles {
		if k.Paste {
			return nil
		}

		switch key {
		case "enter", "ctrl+s":
			return c.applyProfile(e.cfg)
		case "/":
			return nil
		}
	}

	if !e.profiles && !e.searching && e.hex == "" && !k.Paste && k.Type == tea.KeyRunes && len(k.Runes) > 1 && k.Runes[0] == '/' {
		e.searching = true
		e.query = ""
		e.selected = 0
		e.previewOnly = false
		k.Runes = k.Runes[1:]
	}

	if e.hex != "" || e.searching {
		switch key {
		case "esc":
			if e.hex == "" {
				e.query = ""
				e.selected = 0
			}

			e.hex = ""
			e.searching = false
		case "enter":
			if e.hex != "" {
				if len(e.hex) != 7 || !theme.ValidColor(e.hex) {
					e.problem = "Enter six hex digits"
					return nil
				}

				*rows[e.selected].color = e.hex
				e.preset = "Custom"
				e.hex = ""
			}

			e.searching = false
		case "backspace":
			if e.hex != "" {
				e.hex = e.hex[:max(1, len(e.hex)-1)]
			} else if e.query != "" {
				r := []rune(e.query)
				e.query = string(r[:len(r)-1])
				e.selected = 0
			}
		default:
			if k.Type == tea.KeyRunes || k.Type == tea.KeySpace {
				if k.Type == tea.KeySpace {
					k.Runes = []rune{' '}
				}

				for _, r := range k.Runes {
					if e.hex != "" {
						if strings.ContainsRune("0123456789abcdefABCDEF", r) && len(e.hex) < 7 {
							e.hex += string(r)
						}
					} else if r >= ' ' && r < 127 && len(e.query) < 64 {
						e.query += string(r)
						e.selected = 0
						e.scroll = 0
					}
				}
			}
		}

		return nil
	}

	if k.Paste {
		return nil
	}

	switch key {
	case "esc":
		if e.previewOnly {
			e.previewOnly = false
		} else if e.query != "" {
			e.query = ""
			e.selected = 0
		} else {
			c.look = nil
		}
	case "ctrl+s":
		if err := e.cfg.SaveAppearance(c.cfg); err != nil {
			e.problem = "Not saved · " + singleLine(err.Error())
			return nil
		}

		if c.cfg.UI.ShowBash != e.cfg.UI.ShowBash || c.cfg.UI.Appearance.DetailedTools != e.cfg.UI.Appearance.DetailedTools {
			c.expanded = e.cfg.UI.ShowBash
			c.toolDetails = e.cfg.UI.ShowBash && e.cfg.UI.Appearance.DetailedTools
		}

		c.cfg.UI, c.cfg.Palette = e.cfg.UI, e.cfg.Palette
		c.look = nil
		c.applyAppearance()

		return c.showNotice("Appearance saved")
	case "/":
		e.searching = true
		e.query = ""
		e.selected = 0
		e.previewOnly = false
	case "v":
		e.previewOnly = !e.previewOnly
	case "p":
		e.current = !e.current
		e.scroll = 0
	case "up", "down", "tab", "shift+tab":
		step := 1
		if key == "up" || key == "shift+tab" {
			step = -1
		}

		for i := range len(rows) {
			old := rows[e.selected].group
			e.move(rows, step)

			if key == "up" || key == "down" || rows[e.selected].group != old || i == len(rows)-1 {
				break
			}
		}
	case "pgdown":
		e.scroll += 3
	case "pgup":
		e.scroll -= 3
	case "left", "right", " ", "enter", "r", "#":
		if len(rows) == 0 {
			return nil
		}

		row := rows[e.selected]
		if (key == "#" || key == "enter") && row.color != nil {
			e.hex = "#"
			return nil
		}

		if key == "#" {
			return nil
		}

		step := 1

		switch key {
		case "left":
			step = -1
		case "r":
			step = 0
		}

		c.changeAppearance(row, step)
	}

	return nil
}
