// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Parse only a bounded subset. Unsupported statements must leave the entire
// fence visible, never silently drop a node or link from a diagram.
var (
	flowHeader    = regexp.MustCompile(`^(?:flowchart|graph)\s+(LR|RL|TD|TB|BT)$`)
	flowID        = regexp.MustCompile(`^[a-zA-Z_0-9][a-zA-Z_0-9]*(?:-[a-zA-Z_0-9]+)*`)
	flowArrow     = regexp.MustCompile(`^(-->|-\.->|==>)(?:\s*\|([^|]+)\|)?`)
	flowTextArrow = regexp.MustCompile(`^(--|-\.|==)\s+(.+?)\s+(-->|\.->|==>)`)
	flowBreak     = regexp.MustCompile(`(?i)<br\s*/?>`)
)

type flowNode struct {
	id, label string
	group     int
	cylinder  bool
}
type flowLink struct {
	from, to     *flowNode
	style, label string
	used         bool
}
type flowGraph struct {
	direction string
	titles    []string
	nodes     []*flowNode
	links     []*flowLink
}

func flowLabel(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}

	return flowBreak.ReplaceAllString(s, "\n")
}

func readFlowNode(s string) (flowNode, string) {
	id := flowID.FindString(s)
	n := flowNode{id: id}

	s = strings.TrimSpace(s[len(id):])
	for _, pair := range [][2]string{{"[(", ")]"}, {"[", "]"}, {"((", "))"}, {"(", ")"}, {"{", "}"}} {
		if !strings.HasPrefix(s, pair[0]) {
			continue
		}

		text, rest, ok := strings.Cut(s[len(pair[0]):], pair[1])
		if !ok || strings.TrimSpace(text) == "" {
			return flowNode{}, ""
		}

		n.label = flowLabel(text)
		n.cylinder = pair[0] == "[("
		s = strings.TrimSpace(rest)

		break
	}

	return n, s
}

func (g *flowGraph) parse(raw string) bool {
	group := 0
	g.titles = []string{""}
	nodes := map[string]*flowNode{}

	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ";"))
		if s == "" || strings.HasPrefix(s, "%%") {
			continue
		}

		if g.direction == "" {
			m := flowHeader.FindStringSubmatch(s)
			if m == nil {
				return false
			}

			g.direction = m[1]

			continue
		}

		if title, ok := strings.CutPrefix(s, "subgraph "); ok {
			if group != 0 {
				return false
			}

			title = strings.TrimSpace(title)
			if strings.Contains(title, "[") {
				n, rest := readFlowNode(title)
				if rest != "" || n.label == "" {
					return false
				}

				title = n.label
			}

			if title == "" || len(g.titles) > 32 {
				return false
			}

			group = len(g.titles)
			g.titles = append(g.titles, title)

			continue
		}

		if s == "end" {
			if group == 0 {
				return false
			}

			group = 0

			continue
		}

		var link *flowLink

		for {
			n, rest := readFlowNode(s)
			if n.id == "" || len(n.id) > 96 || len(n.label) > 512 || strings.Count(n.label, "\n") > 5 {
				return false
			}

			node := nodes[n.id]
			if node == nil {
				n.group = group
				node = &n
				nodes[n.id] = node
				g.nodes = append(g.nodes, node)
			} else if n.label != "" {
				node.label, node.cylinder = n.label, n.cylinder
			}

			if link != nil {
				link.to = node
				g.links = append(g.links, link)
			}

			if len(g.nodes) > 64 || len(g.links) > 128 {
				return false
			}

			if rest == "" {
				break
			}

			m := flowArrow.FindStringSubmatch(rest)
			if m == nil {
				m = flowTextArrow.FindStringSubmatch(rest)
				if m == nil || (m[1]+">" != m[3] && (m[1] != "-." || m[3] != ".->")) {
					return false
				}

				m[1] = m[3]
				if m[1] == ".->" {
					m[1] = "-.->"
				}
			}

			if len(m[2]) > 256 {
				return false
			}

			link = &flowLink{from: node, style: m[1], label: flowLabel(m[2])}
			s = strings.TrimSpace(rest[len(m[0]):])
		}
	}

	return group == 0 && len(g.nodes) > 0
}

func (n *flowNode) box() string {
	text := n.label
	if text == "" {
		text = n.id
	} else if n.group != 0 {
		text = n.id + " · " + text
	}

	lines := strings.Split(text, "\n")
	w := lipgloss.Width(text)
	rule := strings.Repeat("─", w+2)

	rows := []string{"╭" + rule + "╮"}
	if n.cylinder {
		rows = append(rows, "├"+rule+"┤")
	}

	for _, line := range lines {
		pad := w - ansi.StringWidth(line)
		rows = append(rows, "│ "+strings.Repeat(" ", pad/2)+line+strings.Repeat(" ", pad-pad/2)+" │")
	}

	return strings.Join(append(rows, "╰"+rule+"╯"), "\n")
}

func (e *flowLink) arrow(vertical, reverse bool) string {
	line, tip := "─", "▶"

	switch e.style {
	case "-.->":
		line = "┄"
	case "==>":
		line = "═"
	}

	if reverse {
		tip = "◀"
	}

	label := e.label

	if vertical {
		if reverse {
			tip = "▲"
		} else {
			tip = "▼"
		}

		switch line {
		case "─":
			line = "│"
		case "┄":
			line = "┊"
		case "═":
			line = "║"
		}

		if label != "" {
			line += " " + label
		}

		if reverse {
			return tip + "\n" + line
		}

		return line + "\n" + tip
	}

	if label != "" {
		label = " " + label + " "
	}

	if reverse {
		return tip + line + label + line
	}

	return line + label + line + tip
}

// Lay out each edge once. Repeat shared endpoints on separate paths instead
// of drawing ambiguous crossings. Cross-group edges use the IDs in the boxes.
func (g *flowGraph) draw(width int) string {
	var rows []string

	reverse := g.direction == "RL" || g.direction == "BT"

	vertical := g.direction != "LR" && g.direction != "RL"
	for group, title := range g.titles {
		if group != 0 {
			rows = append(rows, "◆ "+title)
		}

		seen := map[*flowNode]bool{}

		for _, first := range g.links {
			if first.used || first.from.group != group || first.to.group != group {
				continue
			}

			parts := []string{first.from.box()}
			span := lipgloss.Width(parts[0])

			for e := first; e != nil; {
				arrow, box := e.arrow(vertical, reverse), e.to.box()
				if !vertical {
					span += lipgloss.Width(arrow) + lipgloss.Width(box)
					if span > width && e != first {
						break
					}
				}

				e.used = true
				seen[e.from], seen[e.to] = true, true

				parts = append(parts, arrow, box)
				last := e.to
				e = nil

				for _, next := range g.links {
					if !next.used && next.from == last && next.to.group == group {
						e = next
						break
					}
				}
			}

			if reverse {
				slices.Reverse(parts)
			}

			var path string
			if vertical {
				path = lipgloss.JoinVertical(lipgloss.Center, parts...)
			} else {
				path = lipgloss.JoinHorizontal(lipgloss.Center, parts...)
			}

			if lipgloss.Width(path) > width {
				return ""
			}

			rows = append(rows, path)
		}

		for _, n := range g.nodes {
			if n.group == group && !seen[n] {
				rows = append(rows, n.box())
			}
		}
	}

	for _, e := range g.links {
		if !e.used {
			rows = append(rows, e.from.id+" "+e.arrow(false, false)+" "+e.to.id)
		}
	}

	view := strings.Join(rows, "\n")
	if lipgloss.Width(view) > width {
		return ""
	}

	return view
}

func renderMermaid(raw string, width int) string {
	if len(raw) > 16384 || width < 12 || strings.IndexFunc(raw, func(r rune) bool { return Clean(r) != r }) >= 0 {
		return ""
	}

	var g flowGraph
	if !g.parse(ExpandTabs(raw)) {
		return ""
	}

	return g.draw(width)
}
