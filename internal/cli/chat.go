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

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/skills"
)

// Keep prose on the terminal default foreground and all surfaces on its
// background. Accents and syntax use terminal palette slots, not fixed RGB.
var (
	accent  = lipgloss.NewStyle().Bold(true)
	warning = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.ANSIColor(1))
	marker  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.ANSIColor(6))
	dim     = lipgloss.NewStyle().Faint(true)
)

type entry struct {
	buttons  []replyButton
	rendered string
	columns  int
	prefix   string
	text     string
	calls    []string
}

const inputPrompt = "┃ "

type inputState struct {
	picker        string
	editIndex     int
	mention       string
	files         []choice
	pastes        []string
	images        []string
	pasting       bool
	pasteID       int
	historyLoaded bool
	editor        textarea.Model
	history       []agent.Input
	pos, selected int
	draft         *agent.Input
	historyDraft  agent.Input
	menu          []choice
}
type chat struct {
	statsPanel              *statsPanel
	lastAnswer              string
	confirmModel, nextModel *modelChoice
	resumeQueue             bool
	terminalActions
	runState
	lastLimits     time.Time
	checkingLimits *subscriptionResult
	codexLimits    agent.Limits
	frame          int
	welcomeUpdate  string
	stopUpdate     context.CancelFunc
	transcript
	inputState
	queue         []queuedInput
	queueID       uint64
	queuePicker   *queuePicker
	queueDraft    *agent.Input
	warned        time.Time
	startupSkills []string
	sessions      []agent.Summary
	emit          func(agent.ToolEvent)
	ctx           context.Context
	cfg           configFile
	agent         *agent.Agent
	terminal      io.Writer
	width, height int
	initial       string
	workspace     skills.Workspace
	steer         steeringQueue
}

type result struct {
	elapsed time.Duration
	answer  string
	err     error
}
type tick struct{}

func runChat(ctx context.Context, in, out *os.File, s *agent.Session, cfg configFile, model agent.Model, alias, input string, workspace skills.Workspace, names []string, onExit func(*agent.Session)) error {
	c := &chat{
		terminal: out, ctx: ctx, cfg: cfg, initial: input, workspace: workspace,
		inputState: inputState{editor: textarea.New()}, transcript: transcript{view: viewport.New(80, 18)}, width: 80, height: 24,
	}
	c.editor.ShowLineNumbers = false
	c.editor.Prompt = inputPrompt
	c.editor.FocusedStyle = textarea.Style{Prompt: marker}
	c.editor.BlurredStyle = c.editor.FocusedStyle
	c.editor.MaxHeight = 0
	c.editor.MaxWidth = 0
	c.editor.SetHeight(1)
	c.editor.SetWidth(80)
	c.expanded = cfg.UI.ShowBash
	c.view.MouseWheelEnabled = cfg.UI.Mouse == nil || *cfg.UI.Mouse

	opts := []tea.ProgramOption{tea.WithContext(ctx), tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen(), tea.WithoutSignalHandler()}
	if c.view.MouseWheelEnabled {
		opts = append(opts, tea.WithMouseCellMotion())
	}

	p := tea.NewProgram(c, opts...)

	c.emit = func(event agent.ToolEvent) { p.Send(event) }

	a, err := c.startAgent(s, model, alias, names)
	if err != nil {
		return err
	}

	c.agent = a
	cfg.configureAgent(a)

	defer func() { c.agent.Session().Close() }()

	c.showHistory()

	_, err = p.Run()

	c.finish()

	c.stopLimits()

	if c.stopUpdate != nil {
		c.stopUpdate()
	}

	onExit(c.agent.Session())

	return err
}

func (c *chat) showHistory() {
	c.lastAnswer = c.agent.Session().LastAnswer()
	if !c.agent.Session().HasTranscript() {
		return
	}

	c.thread = append(c.thread, entry{prefix: "·", text: "Resumed"})
	for item := range c.agent.Session().Transcript {
		switch item.Kind {
		case agent.UserEntry:
			c.history = append(c.history, agent.Input{Text: item.Text, Images: item.Images})
			c.thread = append(c.thread, entry{prefix: inputPrompt, text: strings.Map(clean, attachmentLine(len(item.Images))+previewPrompt(item.Text))})
		case agent.AnswerEntry:
			c.thread = append(c.thread, entry{text: strings.Map(clean, item.Text)})
			if item.Reply != nil {
				c.thread = append(c.thread, entry{prefix: "stats", text: replyStatsLabel(*item.Reply)})
			}
		case agent.ModelEntry:
			c.thread = append(c.thread, entry{prefix: "·", text: "Model · " + strings.Map(clean, item.Text)})
		case agent.FailureEntry:
			label := strings.Map(clean, item.Text)
			if item.RanTool {
				label += " · commands may already have run"
			}

			c.thread = append(c.thread, entry{prefix: "!", text: label})
		case agent.CommandEntry:
			c.recordCommand("$ " + strconv.Quote(item.Text))
		}
	}

	c.pos = len(c.history)
	c.reflow()
	c.view.GotoBottom()
}

func (c *chat) startAgent(s *agent.Session, model agent.Model, alias string, names []string) (*agent.Agent, error) {
	instructions, err := c.workspace.Startup(names)
	if err != nil {
		return nil, err
	}

	a, err := s.Start(model, alias, c.emit, instructions)
	if err != nil {
		return nil, err
	}

	c.startupSkills = names

	return a, nil
}

func (c *chat) resume(id string) error {
	next, err := c.agent.Session().OpenSaved(id)
	if err != nil {
		return err
	}

	if next == c.agent.Session() {
		c.add("Already in this session")
		return nil
	}

	model, alias, err := c.cfg.selectModel(next.Alias)
	if err != nil {
		next.Close()
		return err
	}

	a, err := c.startAgent(next, model, alias, nil)
	if err != nil {
		next.Close()
		return err
	}

	c.open(a)

	return nil
}

func (c *chat) Init() tea.Cmd {
	focus := tea.Batch(c.editor.Focus(), checkIdle(), c.autoUpdate(), c.pollLimits(time.Now(), 5*time.Minute))
	c.warnIdle(time.Now())

	if strings.HasPrefix(c.initial, "/") {
		c.setInput(c.initial)

		if c.agent.Session().Alias == "" {
			return tea.Batch(focus, c.welcome())
		}

		return focus
	}

	if c.initial != "" {
		return tea.Batch(focus, c.send(c.initial))
	}

	return tea.Batch(focus, c.welcome())
}

// In tiny terminals use the editor hint for activity instead of adding a row.
func (c *chat) activityRows() int {
	if c.cancel == nil {
		return 0
	}

	return min(1, max(0, c.height-5))
}

func (c *chat) layout() {
	lines := c.editor.LineCount() + c.editor.LineInfo().Height - 1
	c.editor.SetHeight(max(1, min(lines, 6, c.height-4-c.activityRows())))

	h := max(1, c.height-c.editor.Height()-2-c.hintRows()-c.activityRows()-c.visible()-c.queueHeight())
	if c.view.Height != h {
		bottom := c.view.AtBottom()

		offset := c.view.YOffset

		c.view.Height = h
		if c.cleared > 0 && !c.expanded {
			c.reflow()
		}

		c.view.SetYOffset(offset)

		if bottom {
			c.view.GotoBottom()
		}
	}
}

func attachmentLine(n int) string {
	if n == 0 {
		return ""
	}

	return strings.TrimSpace(imageLabel(n)) + "\n"
}

func previewPrompt(text string) string {
	if utf8.RuneCountInString(text) > 1000 {
		return fmt.Sprintf("[Long prompt · %d lines]", strings.Count(text, "\n")+1)
	}

	return text
}

func (c *chat) send(text string) tea.Cmd {
	c.history = append(c.history, agent.Input{Text: text, Images: c.images})
	c.pos = len(c.history)
	c.view.GotoBottom()
	images := c.images
	c.images = nil
	c.message(inputPrompt, attachmentLine(len(images))+previewPrompt(text))

	return tea.Batch(pulse(), c.runTurn(agent.Input{Text: text, Images: images}))
}

func (c *chat) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	c.showDelivered()

	// Let the editor grow before it scrolls the cursor past the first line.
	if _, mouse := msg.(tea.MouseMsg); !mouse {
		c.editor.SetHeight(max(1, min(6, c.height-4-c.activityRows())))
	}

	switch m := msg.(type) {
	case *subscriptionResult:
		c.showSubscription(m)
	case updateNotice:
		c.add(string(m))
	case updateReady:
		if c.showMascot() {
			c.welcomeUpdate = welcomeUpdateHint()
		} else {
			c.add(updateMessage(string(m)))
		}
	case blink:
		if c.frame == m.frame && c.showMascot() {
			c.frame++
			cmd = c.animate()
		}
	case tea.WindowSizeMsg:
		c.flash = nil
		c.lineClick = lineClick{}
		wasVisible := c.showMascot()
		c.drag = nil
		// Bubble Tea reports the size on startup and after restoring the
		// terminal, but does not restore mouse tracking after ExecProcess.
		if c.view.MouseWheelEnabled {
			cmd = tea.EnableMouseCellMotion
		}

		c.width, c.height = max(1, m.Width), max(1, m.Height)
		c.view.Width = c.width
		c.editor.SetWidth(max(5, c.width))
		c.layout()
		c.reflow()

		if !wasVisible && c.showMascot() {
			cmd = tea.Batch(cmd, c.animate())
		}
	case credentialsChanged:
		c.credentialsChanged(m)
	case loginResult:
		c.add(string(m))
	case handoffResult:
		c.finishHandoff(m)
	case idleCheck:
		cmd = tea.Batch(checkIdle(), c.pollLimits(time.Time(m), 5*time.Minute))
		if refresh := c.refreshIdle(time.Time(m)); refresh != nil {
			cmd = tea.Batch(cmd, refresh, pulse())
		} else {
			c.warnIdle(time.Time(m))
		}
	case refreshResult:
		c.finish()
		c.cacheAlerts()

		c.message("stats", m.label())
		cmd = c.continueWork(m.err == nil)
	case result:
		c.cacheAlerts()

		c.finish()

		suffix := ""
		if c.ranTool {
			suffix = " · commands may already have run"
		}

		if errors.Is(m.err, context.Canceled) {
			c.add("Cancelled" + suffix)
		} else if m.err != nil {
			c.add("! " + m.err.Error() + suffix)
		} else {
			c.lastAnswer = m.answer
			c.message("", m.answer)

			label := answerStats(m.elapsed, c.agent.Stats())
			if stats, ok := c.agent.Session().LastReplyStats(); ok {
				label = replyStatsLabel(stats)
			}

			c.message("stats", label)
		}

		cmd = c.continueWork(m.err == nil)
		if m.err == nil {
			cmd = tea.Batch(cmd, c.pollLimits(time.Now(), time.Minute))
		}
	case editedDraft:
		if m.err != nil {
			c.add("! Editor: " + m.err.Error())
		} else {
			c.pastes = nil
			c.setInput(m.text)
			c.pos = len(c.history)
		}
	case agent.ToolEvent:
		if m.Compacted != nil {
			c.add(compactionLabel(*m.Compacted))
			break
		}

		c.ranTool = true
		if m.Name != "bash" {
			c.message("•", "MCP "+m.Name)

			break
		}

		c.recordCommand("$ " + strconv.Quote(m.Command))
		c.reflow()
	case tick:
		if c.cancel != nil {
			if c.operation == answering {
				c.live = c.agent.Stats()
			}

			c.cacheAlerts()

			cmd = pulse()
		}
	case tea.MouseMsg:
		if c.statsPanel != nil {
			switch m.Button {
			case tea.MouseButtonWheelDown:
				c.statsPanel.offset += 3
			case tea.MouseButtonWheelUp:
				c.statsPanel.offset = max(0, c.statsPanel.offset-3)
			}

			break
		}

		if c.queuePicker == nil {
			cmd = c.mouse(m)
		}
	case clipboardResult:
		c.pasting = false
		if m.err != nil {
			c.add("! Clipboard: " + m.err.Error())
		} else if m.image != "" {
			input := strings.TrimSpace(c.editor.Value())

			command, _, _ := strings.Cut(input, " ")
			if c.picker != "" || c.agent.Session().Alias == "" || (strings.HasPrefix(command, "/") && command != "/queue" && command != "/steer") {
				c.add("Paste screenshots into a message, not a command")
			} else if len(c.images) >= maxImages {
				c.add("Up to 4 images per message")
			} else {
				c.images = append(c.images, m.image)
			}
		} else {
			cmd = c.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(m.text), Paste: true})
		}
	case lineFlashDone:
		if c.flash == m.flash {
			c.flash = nil
		}
	case clipboardCopied:
		if m.viaTerminal {
			c.add("Sent to terminal clipboard")
		} else {
			c.add("Copied to clipboard")
		}
	case pasteError:
		c.add("! Clipboard: " + m.err.Error())
	case tea.KeyMsg:
		c.flash = nil
		c.lineClick = lineClick{}
		c.drag = nil
		cmd = c.key(m)
	default:
		if isCtrlEnter(msg) {
			cmd = c.key(tea.KeyMsg{Type: tea.KeyCtrlQ})
			break
		}

		before := c.editor.Value()

		c.editor, cmd = c.editor.Update(msg)
		if before != c.editor.Value() {
			c.suggest()
		}
	}

	c.refreshQueuePicker()
	c.layout()

	return c, cmd
}
