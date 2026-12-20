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

// Keep text on the terminal's default foreground and background. Only the
// markers use terminal palette slots, never fixed RGB values.
var (
	accent  = lipgloss.NewStyle().Bold(true)
	warning = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.ANSIColor(1))
	marker  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.ANSIColor(6))
	dim     = lipgloss.NewStyle().Faint(true)
)

type entry struct {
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
	history       []string
	pos, selected int
	draft         string
	menu          []choice
}
type chat struct {
	readLimits func(context.Context) (agent.Limits, error)
	runState
	lastLimits     time.Time
	checkingLimits *subscriptionResult
	codexLimits    agent.Limits
	frame          int
	welcomeUpdate  string
	stopUpdate     context.CancelFunc
	transcript
	inputState
	queue         []agent.Input
	warned        time.Time
	startupSkills []string
	sessions      []agent.Summary
	pending       []agent.Input
	emit          func(agent.ToolEvent)
	ctx           context.Context
	cfg           configFile
	session       *agent.Session
	agent         *agent.Agent
	terminal      io.Writer
	width, height int
	initial       string
	workspace     skills.Workspace
	steer         agent.Steering
}

func tokenCount(n int) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}

	value := float64(n) / 1000
	for _, unit := range []string{"K", "M", "B", "T", "P", "E"} {
		if value < 999.95 {
			return strings.TrimSuffix(fmt.Sprintf("%.1f", value), ".0") + unit
		}

		value /= 1000
	}

	return fmt.Sprint(n)
}

func turnStats(elapsed time.Duration, u agent.Usage) string {
	return max(time.Second, elapsed.Round(time.Second)).String() + tokenStats(u)
}

func tokenStats(u agent.Usage) string {
	if !u.Complete {
		return ""
	}

	fresh := "—"
	if u.CacheKnown {
		fresh = tokenCount(u.Input - u.Cached)
	}

	return fmt.Sprintf(" (↑%s/%s ↓%s)", fresh, tokenCount(u.Input), tokenCount(u.Output))
}

type result struct {
	elapsed time.Duration
	answer  string
	err     error
}
type tick struct{}

func runChat(ctx context.Context, in, out *os.File, s *agent.Session, cfg configFile, alias, input string, workspace skills.Workspace, names []string, onExit func(*agent.Session)) error {
	c := &chat{
		terminal: out, ctx: ctx, cfg: cfg, session: s, initial: input, workspace: workspace,
		inputState: inputState{editor: textarea.New()}, transcript: transcript{view: viewport.New(80, 18)}, width: 80, height: 24,
	}
	c.editor.ShowLineNumbers = false
	c.editor.Prompt = inputPrompt
	c.editor.FocusedStyle = textarea.Style{}
	c.editor.BlurredStyle = c.editor.FocusedStyle
	c.editor.MaxHeight = 0
	c.editor.MaxWidth = 0
	c.editor.SetHeight(1)
	c.editor.SetWidth(80)
	c.view.MouseWheelEnabled = true
	p := tea.NewProgram(c, tea.WithContext(ctx), tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithoutSignalHandler())

	c.emit = func(event agent.ToolEvent) { p.Send(event) }

	model := cfg.Models[alias]

	a, err := c.startAgent(s, model, alias, names)
	if err != nil {
		return err
	}

	c.agent = a
	cfg.configureAgent(a)

	defer func() { c.session.Close() }()

	c.showHistory()

	_, err = p.Run()

	c.finish()

	c.stopLimits()

	if c.stopUpdate != nil {
		c.stopUpdate()
	}

	onExit(c.session)

	return err
}

func (c *chat) showHistory() {
	if !c.session.HasTurns() {
		return
	}

	c.thread = append(c.thread, entry{prefix: "·", text: "Resumed"})
	for item := range c.session.Transcript {
		switch item.Kind {
		case agent.UserEntry:
			c.history = append(c.history, item.Text)
			c.thread = append(c.thread, entry{prefix: inputPrompt, text: strings.Map(clean, imageLabel(item.Images)+previewPrompt(item.Text))})
		case agent.AnswerEntry:
			c.thread = append(c.thread, entry{text: strings.Map(clean, item.Text)})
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
	next, err := c.session.OpenSaved(id)
	if err != nil {
		return err
	}

	if next == c.session {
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

	c.open(next, a)

	return nil
}

func (c *chat) Init() tea.Cmd {
	focus := tea.Batch(c.editor.Focus(), checkIdle(), c.autoUpdate(), c.pollLimits(time.Now(), 5*time.Minute))
	c.warnIdle(time.Now())

	if strings.HasPrefix(c.initial, "/") {
		c.setInput(c.initial)

		if c.session.Alias == "" {
			return tea.Batch(focus, c.welcome())
		}

		return focus
	}

	if c.initial != "" {
		return tea.Batch(focus, c.send(c.initial))
	}

	return tea.Batch(focus, c.welcome())
}

// Keep the model line below the editor even during a turn. In tiny
// terminals drop the spacer lines before hiding useful information.
func (c *chat) activityRows() int {
	if c.cancel == nil {
		return 0
	}

	return min(2, max(0, c.height-5))
}

func (c *chat) queueHeight() int {
	if len(c.pending)+len(c.queue) == 0 {
		return 0
	}

	return min(len(c.pending)+len(c.queue)+1, 5, max(0, c.height-c.editor.Height()-4-c.activityRows()))
}

func (c *chat) showDelivered() {
	for n := c.steer.Len(); len(c.pending) > n; {
		c.message(inputPrompt, imageLabel(len(c.pending[0].Images))+previewPrompt(c.pending[0].Text))
		c.pending[0] = agent.Input{}
		c.pending = c.pending[1:]
	}
}

func (c *chat) editPending() {
	updates := c.steer.Take()
	if len(updates)+len(c.queue) == 0 {
		return
	}

	c.pending = c.pending[:len(c.pending)-len(updates)]
	c.history = c.history[:len(c.history)-len(updates)]
	c.pos = len(c.history)

	var texts, images []string
	for _, msg := range append(updates, c.queue...) {
		texts = append(texts, msg.Text)
		images = append(images, msg.Images...)
	}

	c.queue = nil

	c.images = append(images, c.images...)
	if draft := c.editor.Value(); draft != "" {
		texts = append(texts, c.expand(draft))
	}

	c.pastes = nil
	c.setInput(c.foldPaste(strings.Join(texts, "\n")))
}

func (c *chat) layout() {
	lines := c.editor.LineCount() + c.editor.LineInfo().Height - 1
	c.editor.SetHeight(max(1, min(lines, 6, c.height-4-c.activityRows())))

	h := max(1, c.height-c.editor.Height()-3-c.activityRows()-c.visible()-c.queueHeight())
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

func pulse() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return tick{} })
}

func previewPrompt(text string) string {
	if utf8.RuneCountInString(text) > 1000 {
		return fmt.Sprintf("[Long prompt · %d lines]", strings.Count(text, "\n")+1)
	}

	return text
}

func (c *chat) send(text string) tea.Cmd {
	c.history = append(c.history, text)
	c.pos = len(c.history)
	c.view.GotoBottom()
	images := c.images
	c.images = nil
	c.message(inputPrompt, imageLabel(len(images))+previewPrompt(text))

	return tea.Batch(pulse(), c.runTurn(agent.Input{Text: text, Images: images}))
}

func (c *chat) runTurn(input agent.Input) tea.Cmd {
	a := c.agent

	return c.begin(answering, func(ctx context.Context) tea.Msg {
		start := time.Now()

		answer, err := a.TurnWithSteering(ctx, input, &c.steer)
		if err == nil {
			err = ctx.Err()
		}

		return result{answer: answer, err: err, elapsed: time.Since(start)}
	})
}

func (c *chat) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	c.showDelivered()

	// Capture the displayed frame before temporarily expanding the editor.
	if m, ok := msg.(tea.MouseMsg); ok && c.view.MouseWheelEnabled && m.Button == tea.MouseButtonLeft {
		return c, c.selectText(m)
	}

	// Let the editor grow before it scrolls the cursor past the first line.
	c.editor.SetHeight(max(1, min(6, c.height-4-c.activityRows())))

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
			c.message("", m.answer)
			c.message("stats", turnStats(m.elapsed, c.agent.Usage()))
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
		c.ranTool = true
		if m.Name != "bash" {
			c.message("•", "MCP "+m.Name)

			break
		}

		c.recordCommand("$ " + strconv.Quote(m.Command))
		c.reflow()
	case tick:
		if c.cancel != nil {
			if c.operation != generatingBrief {
				c.live = c.agent.Usage()
			}

			c.cacheAlerts()

			cmd = pulse()
		}
	case tea.MouseMsg:
		c.drag = nil
		if c.view.MouseWheelEnabled && m.Action == tea.MouseActionPress && (m.Button == tea.MouseButtonWheelUp || m.Button == tea.MouseButtonWheelDown) {
			if len(c.menu) > 0 {
				step := 1
				if m.Button == tea.MouseButtonWheelUp {
					step = -1
				}

				c.selected = max(0, min(len(c.menu)-1, c.selected+step))
			} else {
				c.view, cmd = c.view.Update(m)
			}
		}
	case clipboardResult:
		c.pasting = false
		if m.err != nil {
			c.add("! Clipboard: " + m.err.Error())
		} else if m.image != "" {
			input := strings.TrimSpace(c.editor.Value())

			command, _, _ := strings.Cut(input, " ")
			if c.picker != "" || c.session.Alias == "" || (strings.HasPrefix(command, "/") && command != "/queue") {
				c.add("Paste screenshots into a message, not a command")
			} else if len(c.images) >= maxImages {
				c.add("Up to 4 images per message")
			} else {
				c.images = append(c.images, m.image)
			}
		} else {
			cmd = c.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(m.text), Paste: true})
		}
	case pasteError:
		c.add("! Clipboard: " + m.err.Error())
	case tea.KeyMsg:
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

	c.layout()

	return c, cmd
}

func (c *chat) key(k tea.KeyMsg) tea.Cmd {
	c.frame = 0
	if c.operation == generatingBrief {
		if k.Type == tea.KeyEsc || k.Type == tea.KeyCtrlC {
			c.stopping = true
			c.cancel()
		}

		return nil
	}

	if k.Paste {
		c.editor.InsertString(c.foldPaste(string(k.Runes)))
		c.pos = len(c.history)
		c.suggest()

		return nil
	}

	if c.picker != "" && c.pickKey(k) {
		return nil
	}

	key := k.String()
	if (c.mention != "" || c.modelMenu()) && (key == "ctrl+p" || key == "ctrl+n") {
		if len(c.menu) == 0 {
			return nil
		}

		key = "down"
		if k.Type == tea.KeyCtrlP {
			key = "up"
		}
	}

	if key == "ctrl+home" {
		c.view.GotoTop()
		return nil
	}

	if key == "ctrl+end" {
		c.view.GotoBottom()
		return nil
	}

	if key == "pgup" || key == "pgdown" {
		if len(c.menu) > 0 {
			step := max(1, c.visible())
			if key == "pgup" {
				step = -step
			}

			c.selected = max(0, min(len(c.menu)-1, c.selected+step))

			return nil
		}

		var cmd tea.Cmd

		c.view, cmd = c.view.Update(k)

		return cmd
	}

	if key == "esc" && len(c.images) > 0 {
		c.images[len(c.images)-1] = ""
		c.images = c.images[:len(c.images)-1]

		return nil
	}

	if c.cancel != nil && (key == "esc" || key == "ctrl+c") {
		c.stopping = true
		c.cancel()

		return nil
	}

	value := c.editor.Value()

	switch key {
	case "ctrl+r":
		if c.cancel == nil && c.editIndex == 0 && c.draft == "" {
			c.pick("history")
		}

		return nil
	case "ctrl+g":
		if c.cancel == nil {
			return c.externalEditor()
		}

		return nil
	case "ctrl+q", "ctrl+enter":
		if c.pasting || !c.validImages() {
			return nil
		}

		if !strings.HasPrefix(strings.TrimSpace(value), "/") {
			c.enqueue(value)
		} else if strings.HasPrefix(value, "/queue ") {
			c.enqueue(strings.TrimPrefix(value, "/queue "))
		}

		return nil
	case "esc", "ctrl+c":
		if name, _, ok := strings.Cut(strings.TrimPrefix(value, settingsPrefix), " "); ok && strings.HasPrefix(value, settingsPrefix) && key == "esc" && c.editIndex == 0 {
			c.settingsBack(name)
			return nil
		}

		if len(c.images) > 0 {
			c.images = nil
			return nil
		}

		if c.editIndex != 0 {
			c.editIndex = 0
			c.setInput("")

			return nil
		}

		if value == "" && key == "ctrl+c" {
			return tea.Quit
		}

		c.restoreDraft()

		if c.editor.Value() == "" {
			c.pastes = nil
		}

		c.pos = len(c.history)

		return nil
	case "ctrl+v":
		return c.pasteClipboard()
	case "ctrl+l":
		return c.clearScreen()
	case "ctrl+o":
		c.toggleBash()
		return nil
	case "ctrl+d":
		if value == "" && c.cancel == nil {
			return tea.Quit
		}
	case "ctrl+p":
		if len(c.images) > 0 {
			c.add("Esc removes the last image before switching models")
			return nil
		}

		if c.cancel != nil {
			c.add("Model switch available after this turn")
			return nil
		}

		if c.editIndex == 0 {
			if !strings.HasPrefix(value, "/") {
				c.draft = value
			}

			return c.executePicker("/model")
		}

		return nil
	case "up", "down":
		step := 1
		if key == "up" {
			step = -1
		}

		if n := len(c.menu); n > 0 {
			c.selected = (c.selected + step + n) % n
			return nil
		}

		if c.picker != "" {
			return nil
		}

		if value == "" && step < 0 {
			c.loadHistory()
		}

		if value == "" || c.pos < len(c.history) {
			c.pos = max(0, min(len(c.history), c.pos+step))

			text := ""
			if c.pos < len(c.history) {
				text = c.history[c.pos]
			}

			c.setInput(c.foldPaste(text))

			return nil
		}
	case "alt+up":
		c.editPending()
		return nil
	case "tab":
		if c.modelMenu() && len(c.menu) > 0 {
			return c.key(tea.KeyMsg{Type: tea.KeyEnter})
		}

		if value == "" && c.cancel == nil && c.editIndex == 0 && len(c.images) == 0 {
			c.pick("edit")
			return nil
		}

		if c.mention != "" && len(c.menu) > 0 {
			c.completeFile()
			return nil
		}

		if strings.HasPrefix(value, settingsPrefix) {
			if len(c.menu) > 0 {
				c.setInput(c.menu[c.selected].value)
			}

			return nil
		}

		if strings.HasPrefix(value, "/resume ") {
			return nil
		}

		if len(c.menu) > 0 {
			c.setInput(c.menu[c.selected].value + " ")
		}

		return nil
	case "enter":
		if c.pasting || !c.validImages() {
			return nil
		}

		if c.mention != "" && len(c.menu) > 0 {
			c.completeFile()
			return nil
		}

		if c.cancel != nil && c.stopping {
			return nil
		}

		if c.editIndex == 0 && strings.HasPrefix(strings.TrimSpace(value), "/") {
			command := strings.TrimSpace(value)
			if len(c.menu) > 0 {
				command = c.menu[c.selected].value
			}

			name, _, _ := strings.Cut(command, " ")
			if name != "/paste" && name != "/queue" {
				if len(c.images) > 0 {
					c.add("Send the images first or press Esc to remove them")
					return nil
				}

				if c.cancel != nil {
					return nil
				}
			}

			return c.execute(strings.TrimSpace(value))
		}

		if c.session.Alias == "" {
			c.add("Choose a model with Ctrl+P or /login first")
			return nil
		}

		if len(c.images) > 0 && strings.TrimSpace(value) == "" {
			value = imagePrompt
		}

		display := value

		value = c.expand(value)
		if strings.TrimSpace(value) == "" {
			return nil
		}

		if c.editIndex != 0 {
			images := c.images
			if err := c.forkForEdit(); err != nil {
				c.add("! " + err.Error())
				return nil
			}

			c.images = images
		}

		if c.cancel != nil {
			input := agent.Input{Text: value, Images: c.images}
			if c.steer.Push(input) {
				c.history = append(c.history, value)
				c.pos = len(c.history)
				c.pending = append(c.pending, input)
				c.images = nil
				c.pastes = nil
				c.setInput("")
			} else {
				c.add("Steering queue full · draft kept")
			}

			return nil
		}

		c.setInput("")
		c.pastes = nil

		label := imageLabel(len(c.images))

		cmd := c.send(value)
		if display != value {
			c.thread[len(c.thread)-1].text = label + strings.Map(clean, display)
			c.reflow()
		}

		return cmd
	case "ctrl+j", "alt+enter":
		k = tea.KeyMsg{Type: tea.KeyEnter}
	}

	var cmd tea.Cmd

	c.editor, cmd = c.editor.Update(k)
	if value != c.editor.Value() {
		c.pos = len(c.history)
		c.suggest()
	}

	return cmd
}
