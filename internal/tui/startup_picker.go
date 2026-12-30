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
	scrollLines  int
	selected     *agent.Session
}

func PickSession(ctx context.Context, in, out *os.File, base *agent.Session, mouseEnabled bool, scrollLines int, notice string) (*agent.Session, error) {
	list, err := base.List()
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	p := newStartupPicker(ctx, base, list, notice)
	reader := &shadeInput{File: in}
	opts := []tea.ProgramOption{tea.WithContext(ctx), tea.WithInput(reader), tea.WithOutput(out), tea.WithAltScreen(), tea.WithoutSignalHandler()}

	if mouseEnabled {
		p.mouseEnabled = true
		p.scrollLines = scrollLines

		opts = append(opts, tea.WithMouseCellMotion())
	}

	program := tea.NewProgram(p, opts...)
	reader.escape = func() { program.Send(tea.KeyMsg{Type: tea.KeyEsc}) }

	if _, err = program.Run(); err != nil {
		if p.selected != nil {
			p.selected.Close()
		}

		return nil, err
	}

	return p.selected, nil
}

func newStartupPicker(ctx context.Context, base *agent.Session, list []agent.Summary, notice string) *startupPicker {
	b := newSessionBrowser(ctx, base, list, screenSize{width: 80, height: 24})
	b.panelNotice = notice
	b.filter("")

	return &startupPicker{c: b}
}

func (p *startupPicker) Init() tea.Cmd { return nil }

func (p *startupPicker) View() string { return p.c.view("") }

func (p *startupPicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	c := p.c
	if p.selected != nil {
		return p, tea.Quit
	}

	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		c.width, c.height = m.Width, m.Height
	case recapResult:
		if c.preview == m.panel {
			m.panel.loading = false
			m.panel.recap = m.text
		}
	case previewTimeout:
		if c.preview == m.panel && m.panel.loading {
			m.panel.loading = false
			m.panel.recap = "Recap timed out · reopen the preview"
		}
	case tea.ResumeMsg:
		if c.preview != nil && c.preview.loading {
			return p, c.previewSession()
		}
	case tea.MouseMsg:
		if p.mouseEnabled {
			c.mouse(m, p.scrollLines)
		}
	case tea.KeyMsg:
		if cmd, handled := c.key(m); handled {
			return p, cmd
		}

		switch m.Type {
		case tea.KeyEsc, tea.KeyCtrlC:
			return p, tea.Quit
		case tea.KeyEnter:
			if id := c.selectedID(); id != "" {
				base, err := c.selectedBase()
				if err != nil {
					c.panelNotice = singleLine(err.Error())
					return p, nil
				}

				s, err := base.OpenSaved(id)
				if errors.Is(err, agent.ErrSessionBusy) {
					c.panelNotice = "Session open elsewhere. Choose another or press Esc."
				} else if err != nil {
					c.panelNotice = singleLine(err.Error())
				} else {
					p.selected = s
					return p, tea.Quit
				}
			}
		}
	}

	return p, nil
}
