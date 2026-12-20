// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"errors"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
)

// The startup picker has no model or journal writer. Only Enter keeps a session lock.
type startupPicker struct {
	c            *sessionBrowser
	mouseEnabled bool
	selected     *agent.Session
}

func PickSession(ctx context.Context, in, out *os.File, base *agent.Session, mouseEnabled bool, notice string) (*agent.Session, error) {
	list, err := base.List()
	if err != nil {
		return nil, err
	}

	if len(list) == 0 {
		return nil, agent.ErrNoSession
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	p := newStartupPicker(ctx, base, list, notice)
	opts := []tea.ProgramOption{tea.WithContext(ctx), tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen(), tea.WithoutSignalHandler()}

	if mouseEnabled {
		p.mouseEnabled = true

		opts = append(opts, tea.WithMouseCellMotion())
	}

	if _, err = tea.NewProgram(p, opts...).Run(); err != nil {
		if p.selected != nil {
			p.selected.Close()
		}

		return nil, err
	}

	return p.selected, nil
}

func newStartupPicker(ctx context.Context, base *agent.Session, list []agent.Summary, notice string) *startupPicker {
	b := &sessionBrowser{
		ctx: ctx, source: base,
		sessionListing: &sessionListing{sessions: list},
		choiceList:     &choiceList{width: 80, height: 24, panelNotice: notice},
	}
	b.filter("")

	return &startupPicker{c: b}
}

func (p *startupPicker) Init() tea.Cmd { return nil }

func (p *startupPicker) View() string {
	c := p.c
	if c.width < 32 || c.height < 8 {
		return "Enlarge terminal · Esc exits"
	}

	if c.statsPanel != nil {
		if c.width >= 96 {
			return c.splitRecap()
		}

		return c.statsPanel.view(c.width, c.height)
	}

	return c.resumeView()
}

func (p *startupPicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	c := p.c
	if p.selected != nil {
		return p, tea.Quit
	}

	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		c.width, c.height = m.Width, m.Height
	case recapResult:
		if c.statsPanel == m.panel {
			m.panel.recap = m.text
		}
	case tea.MouseMsg:
		if p.mouseEnabled && c.statsPanel == nil && c.width >= 32 && c.height >= 8 {
			c.mouse(m)
		}
	case tea.KeyMsg:
		if c.statsPanel != nil {
			if c.statsPanel.recapKey(m) {
				c.statsPanel = nil
			}

			return p, nil
		}

		if c.width < 32 || c.height < 8 {
			if m.Type == tea.KeyEsc || m.Type == tea.KeyCtrlC {
				return p, tea.Quit
			}

			return p, nil
		}

		if cmd, handled := c.key(m); handled {
			return p, cmd
		}

		switch m.Type {
		case tea.KeyEsc, tea.KeyCtrlC:
			return p, tea.Quit
		case tea.KeyEnter:
			if id := c.selectedID(); id != "" {
				s, err := c.source.OpenSaved(id)
				if errors.Is(err, agent.ErrSessionBusy) {
					c.panelNotice = "Session open elsewhere. Choose another or press Esc."
				} else if err != nil {
					c.panelNotice = singleLine(err.Error())
				} else {
					p.selected = s
					return p, tea.Quit
				}
			}
		case tea.KeyBackspace:
			if r := []rune(c.query); len(r) > 0 {
				c.filter(string(r[:len(r)-1]))
			}
		case tea.KeySpace:
			c.filter(c.query + " ")
		case tea.KeyRunes:
			c.filter(c.query + singleLine(string(m.Runes)))
		}
	}

	return p, nil
}
