// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
)

func (c *chat) sessionSource() *agent.Session {
	if c.browser != nil {
		return c.browser
	}

	return c.agent.Session()
}

// The startup picker has no model or journal writer. Only Enter keeps a session lock.
type startupPicker struct {
	c        *chat
	selected *agent.Session
}

func PickSession(ctx context.Context, in, out *os.File, base *agent.Session, cfg config.File, notice string) (*agent.Session, error) {
	list, err := base.List()
	if err != nil {
		return nil, err
	}

	if len(list) == 0 {
		return nil, agent.ErrNoSession
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	c := &chat{ctx: ctx, cfg: cfg, browser: base, sessions: list, width: 80, height: 24, inputState: inputState{editor: textarea.New()}}
	c.setInput("/resume ")
	c.panelNotice = notice
	p := &startupPicker{c: c}
	opts := []tea.ProgramOption{tea.WithContext(ctx), tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen(), tea.WithoutSignalHandler()}

	if cfg.UI.Mouse == nil || *cfg.UI.Mouse {
		c.view.MouseWheelEnabled = true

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

func (p *startupPicker) Init() tea.Cmd { return nil }

func (p *startupPicker) View() string {
	if !p.c.resumePanel() {
		return "Enlarge terminal · Esc exits"
	}

	return p.c.View()
}

func (p *startupPicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	c := p.c

	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		c.width, c.height = m.Width, m.Height
	case recapResult:
		if c.statsPanel == m.panel {
			m.panel.recap = m.text
		}
	case tea.MouseMsg:
		if c.resumePanel() && c.statsPanel == nil && len(c.menu) > 0 {
			return p, c.mouse(m)
		}
	case tea.KeyMsg:
		if p.selected != nil {
			return p, tea.Quit
		}

		if c.statsPanel != nil || c.renameID != "" {
			return p, c.key(m)
		}

		if m.Type == tea.KeyEsc || m.Type == tea.KeyCtrlC {
			return p, tea.Quit
		}

		if !c.resumePanel() {
			return p, nil
		}

		c.panelNotice = ""
		query := strings.TrimPrefix(c.editor.Value(), "/resume ")

		switch m.Type {
		case tea.KeyEnter:
			if len(c.menu) > 0 {
				id := strings.TrimPrefix(c.menu[c.selected].value, "/resume ")

				s, err := c.browser.OpenSaved(id)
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
			if r := []rune(query); len(r) > 0 {
				c.setInput("/resume " + string(r[:len(r)-1]))
			}
		case tea.KeyCtrlU:
			c.setInput("/resume ")
		case tea.KeySpace:
			if query == "" {
				return p, c.previewSession()
			}

			c.setInput("/resume " + query + " ")
		case tea.KeyRunes:
			c.setInput("/resume " + query + singleLine(string(m.Runes)))
		case tea.KeyTab, tea.KeyCtrlR, tea.KeyCtrlF, tea.KeyCtrlT, tea.KeyUp, tea.KeyDown, tea.KeyCtrlP, tea.KeyCtrlN, tea.KeyPgUp, tea.KeyPgDown:
			if !m.Alt && (len(c.menu) > 0 || m.Type == tea.KeyTab) {
				return p, c.key(m)
			}
		}
	}

	return p, nil
}
