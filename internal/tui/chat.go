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

// Package tui runs the interactive terminal chat.
package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/diag"
	"github.com/danilrwx/toki/internal/skills"
	"github.com/danilrwx/toki/internal/terminal"
	"github.com/danilrwx/toki/internal/theme"
)

type entry struct {
	childID    int
	reply      *agent.ReplyStats
	fullPrompt string
	row        int
	buttons    []terminal.Button
	prose      map[int]proseRow
	rendered   string
	columns    int
	prefix     string
	text       string
	calls      []string
	formatted  []shellView
	finished   []agent.ToolFinished
	arguments  string
	tools      toolSummary
	mcp        bool
}

const inputPrompt = "┃ "

type composer struct {
	skillError               string
	skillInfo                map[string]skills.SkillInfo
	skillNames               []string
	recovered                []agent.Input // Review only. Never dispatched by continueWork.
	queueDraft               *agent.Input
	toast                    *briefNotice
	searchFilter, matchPos   int
	matches                  []int
	matchQuery               string
	effortAlias, effortValue string
	confirmation             [32]byte
	pastedShell              bool
	draftDirty               bool
	picker                   string
	editIndex                int
	mention                  string
	files                    []choice
	fileDir                  string
	pastes                   []string
	images                   []string
	pasting                  bool
	pasteID                  int
	historyLoaded            bool
	editor                   textarea.Model
	history                  []agent.Input
	pos                      int
	draft                    *agent.Input
	historyDraft             agent.Input
}
type chat struct {
	keyboardTest      string
	childListening    *agent.Children
	routes            *routeEditor
	tasks             *agent.Tasks
	runningWork       workCounts
	taskPanel         *taskPanel
	agentPanel        *taskPanel
	taskReady         bool
	taskListening     *agent.Tasks
	confirmRecapModel string
	recapJob          *recapJob
	look              *appearanceEditor
	onRetry           func(agent.RetryWait)
	onToolFinished    func(agent.ToolFinished)
	recentModels      []string
	commandUsage      map[string]commandUse
	lastActive        time.Time
	recapShown        bool
	gallery           galleryState
	ibis              *ibisRun
	ibisNotice        *briefNotice
	notices           notificationState
	lastEscape        time.Time
	statsPanel        *statsPanel
	lastAnswer        string
	importChatID      string
	importProject     string
	nextModel         *modelChoice
	nextEffort        *string
	nextTitle         *string
	runningTitle      agent.SessionTitle
	quitAfterTurn     bool

	statuslineEdit        *statuslineEditor
	manualFill            theme.Palette
	ansiSurface           *theme.Palette
	probeShade            bool
	themes                map[string]*theme.Palette
	themeBackground       bool
	themePromptBackground bool
	themeInputBackground  bool
	terminalActions
	runState
	pulsePending     bool
	btw              asidePanel
	diag             *diag.Recorder
	diagOpen         bool
	diagOffset       int
	onDiag           diag.Observer
	aside            *runState
	questions        *agent.SideQuestions
	resumeAfterAside bool

	git            gitStatus
	checkingGit    *config.Statusline
	lastLimits     time.Time
	checkingLimits *subscriptionResult
	codexLimits    agent.Limits
	frame          int
	welcomeUpdate  string
	stopUpdate     context.CancelFunc
	transcript
	composer
	queue         []queuedInput
	queueID       uint64
	queuePicker   *queuePicker
	warned        time.Time
	startupSkills []string
	sessions      []agent.Summary
	browser       *sessionBrowser
	screenSize
	emit     func(agent.ToolEvent)
	ctx      context.Context
	cfg      config.File
	agent    *agent.Agent
	terminal io.Writer
	choiceList
	initial   string
	workspace skills.Workspace
	catalogs  skills.Catalogs
	steer     steeringQueue
}

type result struct {
	elapsed time.Duration
	answer  string
	err     error
}
type tick struct{}

func Run(ctx context.Context, in, out *os.File, s *agent.Session, cfg config.File, model agent.Model, alias, input string, workspace skills.Workspace, names []string, onExit func(*agent.Session)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	c := &chat{
		terminal: out, ctx: ctx, cfg: cfg, initial: input, workspace: workspace,
		composer: composer{editor: textarea.New()}, transcript: transcript{view: viewport.New(80, 18)}, screenSize: screenSize{width: 80, height: 24},
	}
	if shade := envShade(os.Getenv("COLORFGBG")); shade != "" {
		c.ansiSurface = &theme.Palette{1: string(shade)}
	}

	c.applyAppearance()

	c.commandUsage = readCommandUsage(cfg.Paths.Config)
	c.editor.ShowLineNumbers = false
	c.editor.Prompt = inputPrompt
	c.editor.FocusedStyle = textarea.Style{Prompt: terminal.Marker}
	c.editor.BlurredStyle = c.editor.FocusedStyle
	c.editor.MaxHeight = 0
	c.editor.MaxWidth = 0
	c.editor.SetHeight(1)
	c.editor.SetWidth(80)
	c.expanded = cfg.UI.ShowBash
	c.toolDetails = cfg.UI.ShowBash && cfg.UI.Appearance.DetailedTools
	c.applyMouse()

	c.notices.program = os.Getenv("TERM_PROGRAM")
	c.notices.kitty = os.Getenv("KITTY_WINDOW_ID") != ""
	c.notices.tmux = os.Getenv("TMUX") != ""

	reader := &shadeInput{File: in}

	opts := []tea.ProgramOption{tea.WithContext(ctx), tea.WithInput(reader), tea.WithOutput(out), tea.WithAltScreen(), tea.WithReportFocus(), tea.WithoutSignalHandler()}
	if c.view.MouseWheelEnabled {
		opts = append(opts, tea.WithMouseCellMotion())
	}

	if !cfg.NoColor && !cfg.UI.Appearance.Monochrome && term.IsTerminal(in.Fd()) && term.IsTerminal(out.Fd()) {
		c.probeShade = true
	}

	p := tea.NewProgram(c, opts...)
	reader.escape = func() { p.Send(tea.KeyMsg{Type: tea.KeyEsc}) }

	if c.probeShade {
		reader.report = func(color surfaceColor) { p.Send(color) }
	}

	c.onToolFinished = func(done agent.ToolFinished) { p.Send(done) }
	c.onRetry = func(wait agent.RetryWait) { p.Send(wait) }

	c.emit = func(event agent.ToolEvent) { p.Send(event) }
	if diag.Available {
		c.diag = diag.NewRecorder(500)
		logFile := diag.OpenFileLog(cfg.Paths.Cache)
		c.onDiag = func(event diag.Event) {
			if logFile != nil {
				logFile.Write(event)
			}

			p.Send(event)
		}

		if logFile != nil {
			defer logFile.Close()
		}
	}

	defer func() { _ = c.catalogs.Close() }()

	prepared, err := c.catalogs.Prepare(workspace, cfg.Skills.Discovery)
	if err != nil {
		return err
	}

	prepared.Tool, prepared.Command = c.cfg.BindSkills(prepared.SkillDir, prepared.Load)
	c.workspace = prepared

	a, err := c.startAgent(s, model, alias, names)
	if err != nil {
		return err
	}

	c.agent = a

	c.resetTasks(a)

	if c.onDiag != nil {
		a.OnDiagnostic(c.onDiag)
	}

	a.SetInteractive()
	a.Configure(c.cfg.AgentSettings(alias))

	defer func() { c.agent.Session().Close() }()

	c.showHistory()

	if input == "" {
		c.recoverDraft()
		c.resumeRecap(time.Now())
	}

	_, err = p.Run()

	c.endRecap()
	c.finish()
	c.agent.DisableTasks()
	c.recoverPending()

	if c.draftDirty || c.hasDraft() && c.initial == "" {
		err = errors.Join(err, c.saveDraft())
	}

	c.stopLimits()

	if c.stopUpdate != nil {
		c.stopUpdate()
	}

	onExit(c.agent.Session())

	return err
}

func (c *chat) Init() tea.Cmd {
	focus := tea.Batch(c.requestShade(), c.editor.Focus(), checkIdle(), c.autoUpdate(), c.pollLimits(time.Now(), 5*time.Minute), c.refreshGit(), c.listenTasks(), c.listenChildren())
	c.warnIdle(time.Now())

	if IsSlashCommand(c.initial) {
		c.recoverDraft()

		if c.editor.Value() != "" || len(c.images) > 0 {
			c.stashDraft()
		}

		c.setInput(c.initial)

		if c.agent.Session().Alias == "" {
			return tea.Batch(focus, c.welcome())
		}

		return focus
	}

	if c.initial != "" {
		if agent.PossibleSecret(c.initial) || strings.HasPrefix(c.initial, "!") {
			c.setDraft(agent.Input{Text: c.initial})
			c.pastedShell = true
			c.add("! Review the initial prompt before sending")

			return focus
		}

		cmd := c.send(c.initial)
		c.submitted = &agent.Input{Text: c.initial}
		c.recoverDraft()

		return tea.Batch(focus, cmd, c.schedulePulse())
	}

	return tea.Batch(focus, c.welcome())
}

// In tiny terminals use the editor hint for activity instead of adding a row.
func (c *chat) activityRows() int {
	if c.cancel == nil && c.runningWork == (workCounts{}) {
		return 0
	}

	return min(1, max(0, c.height-5))
}

func (c *chat) clearScreen() tea.Cmd {
	c.frame = 0
	c.btw.hidden = true
	c.cleared = len(c.thread)
	c.expanded = false
	c.toolDetails = false
	c.reflow()
	c.view.GotoBottom()

	return nil
}

func (c *chat) inputAreaRows() int {
	return c.composerRows() + c.ibisRows()
}

func (c *chat) composerRows() int {
	return c.editorRows() + c.hintRows() + c.statusRows() + c.activityRows() + c.visible() + c.queueHeight() + c.searchBorders()
}

func (c *chat) shadeInput() bool {
	_, _, enabled := c.backgroundSettings()
	return enabled && !c.cfg.NoColor && !c.appearance.Monochrome && c.width >= 8 && (c.surfacePalette() != nil || strings.HasPrefix(c.appearance.Input.Fill, "#"))
}

func (c *chat) inputSurface() terminal.Surface {
	box := messageSurface(c.appearance.Input, c.width, c.surfacePalette(), c.shadeInput())
	if c.height < 10 {
		box.Top, box.Bottom, box.Pad = false, false, 0
	} else {
		box.Pad = min(box.Pad, max(0, (c.height-9)/2+1))
	}

	return box
}
func (c *chat) editorPadding() int { return c.inputSurface().ExtraRows() }
func (c *chat) editorRows() int    { return c.editor.Height() + c.editorPadding() }
func (c *chat) editorLimit() int {
	limit := c.appearance.MaxLines
	if limit == 0 {
		limit = 6
	}

	return max(1, min(limit, c.height-3-c.editorPadding()-c.statusRows()-c.activityRows()))
}

// LineInfo counts wraps only on the cursor line. Visit the other lines on
// a copy so measuring a draft never moves the user's cursor.
func draftHeight(editor textarea.Model, limit int) int {
	lines := editor.LineCount()
	if lines >= limit {
		return limit
	}

	lines += editor.LineInfo().Height - 1
	above := editor

	for above.Line() > 0 && lines < limit {
		above.CursorStart()
		above.CursorUp()
		lines += above.LineInfo().Height - 1
	}

	for editor.Line()+1 < editor.LineCount() && lines < limit {
		editor.CursorEnd()
		editor.CursorDown()
		lines += editor.LineInfo().Height - 1
	}

	return min(lines, limit)
}

func (c *chat) layout() {
	// Freeze the counters for this frame so layout, drawing and hit testing agree.
	c.runningWork.agents = c.agent.Children().Running()
	c.runningWork.jobs, c.runningWork.monitors = c.tasks.Running()

	box := c.inputSurface()
	c.editor.SetPromptFunc(ansi.StringWidth(box.Marker), box.Prefix)
	c.editor.SetWidth(max(3, c.width-box.Left-box.Right))
	c.editor.SetHeight(draftHeight(c.editor, c.editorLimit()))

	base := c.inputAreaRows()

	h := max(1, c.height-base-c.asideRows(base)-1)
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

func promptEntry(text string, images int) entry {
	e := entry{prefix: inputPrompt}
	if utf8.RuneCountInString(text) > 1000 {
		e.fullPrompt = attachmentLine(images) + text
		text = fmt.Sprintf("[Long prompt · %d lines]", strings.Count(text, "\n")+1)
	}

	e.text = attachmentLine(images) + strings.Map(terminal.Clean, text)

	return e
}

// A preview result can be lost across suspend or wake. Restart a preview that
// is still showing its placeholder instead of leaving it loading forever.
func (c *chat) retryLoadingPreview() tea.Cmd {
	if c.browser == nil || c.browser.preview == nil || !c.browser.preview.loading {
		return nil
	}

	return c.browser.previewSession()
}

func (c *chat) send(text string) tea.Cmd {
	c.frame = 0
	c.history = append(c.history, agent.Input{Text: text, Images: c.images})
	c.pos = len(c.history)
	c.view.GotoBottom()
	images := c.images
	c.images = nil
	c.thread = append(c.thread, promptEntry(text, len(images)))
	c.reflow()

	return c.runTurn(agent.Input{Text: text, Images: images})
}

func (c *chat) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if c.themes != nil || c.cfg.UI.CodeBackground || c.cfg.UI.PromptBackground || c.cfg.UI.Appearance.ReplyBackground || c.cfg.Palette != nil {
		defer c.syncBackgrounds()
	}

	if key, ok := extendedKey(msg); ok {
		msg = key
	}

	var cmd tea.Cmd

	wasDraftOnly := c.operation.draftOnly()
	c.showDelivered()

	// Let the editor grow before it scrolls the cursor past the first line.
	if _, mouse := msg.(tea.MouseMsg); !mouse && c.ibis == nil {
		c.editor.SetHeight(c.editorLimit())
	}

	switch m := msg.(type) {
	case childWake:
		if m.owner == c.agent.Children() {
			c.childListening = nil
			c.refreshChildren()
			c.taskReady = true
		}
	case taskWake:
		if m.owner == c.tasks {
			c.taskReady = true
			c.taskListening = nil
		}
	case taskFrame:
		if m.panel == c.taskPanel && c.taskPanel != nil {
			cmd = c.taskPanel.tick()
		}
	case recapResult:
		if c.browser != nil && c.browser.preview == m.panel {
			m.panel.loading = false
			m.panel.recap = m.text
		}
	case previewTimeout:
		if c.browser != nil && c.browser.preview == m.panel && m.panel.loading {
			m.panel.loading = false
			m.panel.recap = "Recap timed out · reopen the preview"
		}
	case tea.FocusMsg:
		cmd = tea.Batch(c.retryLoadingPreview(), c.requestShade())
		c.returnToChat(time.Now())
		c.notices.focusKnown = true
		c.notices.focused = true
	case tea.ResumeMsg:
		cmd = tea.Batch(c.retryLoadingPreview(), c.requestShade())
	case tea.BlurMsg:
		c.lastActive = time.Now()
		c.notices.focusKnown = true
		c.notices.focused = false
	case gitResult:
		checked := c.checkingGit

		c.checkingGit = nil
		if m.dir != c.cfg.Paths.Project {
			cmd = c.refreshGit()
			break
		}

		c.git = m.status
		// A widget enabled during a Git check may need data that was not requested.
		if checked != nil {
			current := c.displayStatusline()
			for _, w := range []config.Widget{config.WidgetGitDiff, config.WidgetGitDirty, config.WidgetGitSync} {
				if current.Has(w) && !checked.Has(w) {
					cmd = c.refreshGit()
					break
				}
			}
		}
	case *subscriptionResult:
		c.showSubscription(m)
	case updateNotice:
		c.add(string(m))
	case updateReady:
		if c.canAnimateMascot() {
			c.welcomeUpdate = welcomeUpdateHint()
		} else {
			c.add(terminal.UpdateMessage(string(m)))
		}
	case ibisTick:
		if c.ibis == m.run {
			m.run.timerPending = false
			if c.ibisFits() {
				if outcome := m.run.advance(); outcome != ibisContinue {
					cmd = c.endIbis(outcome)
				}
			}
		}
	case blink:
		if c.frame == m.frame && c.canAnimateMascot() {
			c.frame++
			cmd = c.animate()
		}
	case shadeRefresh:
		cmd = c.refreshShade()
	case surfaceColor:
		if c.ansiSurface == nil || c.ansiSurface[1] != string(m) {
			c.ansiSurface = &theme.Palette{1: string(m)}
			c.applyAppearance()
		}
	case tea.WindowSizeMsg:
		c.flash = nil
		c.lineClick = lineClick{}
		wasAnimating := c.canAnimateMascot()
		c.drag = nil
		// Bubble Tea reports the size on startup and after restoring the
		// terminal, but does not restore mouse tracking after ExecProcess.
		if c.view.MouseWheelEnabled {
			cmd = tea.EnableMouseCellMotion
		}

		c.width, c.height = max(1, m.Width), max(1, m.Height)
		if c.browser != nil {
			c.browser.screenSize = c.screenSize
		}

		c.view.Width = c.width
		c.layout()
		c.reflow()

		if !wasAnimating && c.canAnimateMascot() {
			cmd = tea.Batch(cmd, c.animate())
		}
	case credentialsChanged:
		c.credentialsChanged(m)
	case loginResult:
		c.add(string(m))
	case *shellResult:
		if c.shell == m {
			c.finishShell(*m)
		}
	case asideResult:
		stopped := c.stopping

		resume := c.operation == askingAside && c.questions != nil
		if c.aside != nil {
			stopped = c.aside.stopping
			c.aside.cancel()
			c.aside.join()
			c.aside = nil
		} else {
			c.finish()
		}

		c.btw.finish(m, stopped || errors.Is(m.err, context.Canceled))

		if resume {
			c.stopping = false
			cmd = c.continueWork(c.resumeAfterAside)
		}
	case summaryResult:
		c.finish()

		switch {
		case errors.Is(m.err, context.Canceled):
			c.add("Compaction cancelled")
		case m.err != nil:
			c.add("! " + terminal.RequestError(m.err).Error())
		default:
			after, _ := c.agent.ContextSize()
			c.add(fmt.Sprintf("Context summarized · %d → ~%d tokens · /context restore to undo", m.before, after) + tokenStats(m.usage))
		}
	case handoffResult:
		// Finish a pending paste in its original draft before switching chats.
		if c.pasting {
			c.pendingHandoff = &m
		} else {
			c.finishHandoff(m)
		}
	case idleCheck:
		if c.cancel == nil && c.draftDirty && c.agent.Session().HasTranscript() {
			if err := c.saveDraft(); err != nil {
				c.add("! Save draft: " + err.Error())
			}
		}

		cmd = tea.Batch(checkIdle(), c.pollLimits(time.Time(m), 5*time.Minute), c.refreshGit())
		if refresh := c.refreshIdle(time.Time(m)); refresh != nil {
			cmd = tea.Batch(cmd, refresh)
		} else {
			c.warnIdle(time.Time(m))
		}
	case refreshResult:
		c.finish()
		c.cacheAlerts()

		if m.err != nil || !c.appearance.HideRefresh {
			c.message("stats", m.label())
		}

		cmd = c.continueWork(m.err == nil)
	case *recapJob:
		if c.recapJob == m {
			c.endRecap()

			if m.show {
				if text := m.update.Text(); text != "" {
					c.message("·", "Recap\n"+text)
				} else {
					c.add("! Recap · " + m.update.Failure)
				}
			}
		}
	case result:
		c.lastActive = time.Now()
		c.recapShown = false
		c.preview = ""
		c.cacheAlerts()

		c.finishRun(m.err == nil)

		if warning := c.agent.Session().TakeSelectionError(); warning != nil {
			c.add(terminal.SelectionWarning(warning))
		}

		suffix := ""
		if c.ranTool {
			suffix = " · commands may already have run"
		}

		if errors.Is(m.err, context.Canceled) {
			c.add("Cancelled" + suffix)
		} else if m.err != nil {
			if c.agent.CanRetry() {
				suffix += " · /retry Try again · /model Change model"
			}

			c.add("! " + terminal.RequestError(m.err).Error() + suffix)
		} else {
			c.lastAnswer = m.answer
			c.message("", m.answer)

			label, ok := c.agent.Session().LastReplyStats()
			if !ok {
				stats := c.agent.Stats()
				label = agent.ReplyStats{Elapsed: m.elapsed, Turn: stats.Turn, Request: stats.Request}
			}

			c.thread = append(c.thread, replyEntry(label))
			c.reflow()
		}

		quitting := c.quitAfterTurn
		if quitting {
			c.taskReady = false
			c.quitAfterTurn = false
			cmd = tea.Quit
		} else if c.aside != nil {
			c.resumeAfterAside = m.err == nil && !c.stopping
			c.runState = *c.aside
			c.aside = nil
		} else {
			cmd = c.continueWork(m.err == nil)
		}

		c.notify(m)
		cmd = tea.Batch(cmd, c.finishIbisTurn())

		if m.err == nil && !quitting {
			cmd = tea.Batch(cmd, c.pollLimits(time.Now(), time.Minute), c.startRecap(false))
		}
	case editedDraft:
		if m.err != nil {
			c.add("! Editor: " + m.err.Error())
		} else {
			c.pastes = nil
			c.setInput(m.text)
			c.pos = len(c.history)
		}
	case diag.Event:
		if c.diag != nil {
			c.diag.Add(m)

			if c.diagOpen {
				c.diagOffset = 0
			}
		}
	case agent.RetryWait:
		c.retryWait = m
	case agent.ToolFinished:
		c.finishTool(m)
		c.reflow()
	case agent.ToolEvent:
		c.preview = ""
		if m.Commentary != "" {
			c.appendReply(m.Commentary)
			c.reflow()

			break
		}

		if m.Compacted != nil {
			c.add(terminal.CompactionLabel(*m.Compacted))
			break
		}

		c.ranTool = true

		if m.ChildID != 0 {
			c.recordAgent(m.ChildID, m.Command, m.Arguments)
		} else if m.Name == "bash" {
			c.recordCommand("$ " + m.Command)
		} else {
			c.recordTool(m.Name, true)
			c.thread[len(c.thread)-1].arguments = safeToolArguments(m.Arguments)
		}

		c.thread[len(c.thread)-1].tools.started = time.Now()
		c.reflow()
	case tick:
		c.pulsePending = false
		if c.cancel != nil {
			if c.operation == answering {
				c.live = c.agent.Stats()
				if n := len(c.thread); n > 0 {
					tools := &c.thread[n-1].tools
					if !tools.started.IsZero() {
						tools.live = time.Since(tools.started)

						c.reflow()
					}
				}

				if c.stream != nil {
					if text := c.stream.snapshot(); text != c.preview {
						c.preview = text
						c.reflow()
					}
				}
			}

			c.cacheAlerts()
		}
	case tea.MouseMsg:
		c.lastActive = time.Now()
		if c.ibis != nil && m.Button != tea.MouseButtonWheelUp && m.Button != tea.MouseButtonWheelDown {
			break
		}

		switch c.activeOverlay() {
		case taskOverlay:
			cmd = c.taskMouse(m)
		case diagOverlay:
			if c.view.MouseWheelEnabled {
				switch m.Button {
				case tea.MouseButtonWheelDown:
					c.diagOffset--
				case tea.MouseButtonWheelUp:
					c.diagOffset++
				}
			}
		case appearanceOverlay:
			c.appearanceMouse(m)
		case asideOverlay:
			if c.view.MouseWheelEnabled {
				switch m.Button {
				case tea.MouseButtonWheelDown:
					c.btw.offset += c.view.MouseWheelDelta
				case tea.MouseButtonWheelUp:
					c.btw.offset -= c.view.MouseWheelDelta
				}
			}
		case routeOverlay, galleryOverlay, queueOverlay:
			break
		case statsOverlay:
			if c.statsPanel.tools != nil {
				switch m.Button {
				case tea.MouseButtonWheelDown:
					cmd = c.toolKey("down")
				case tea.MouseButtonWheelUp:
					cmd = c.toolKey("up")
				}

				break
			}

			switch m.Button {
			case tea.MouseButtonWheelDown:
				c.statsPanel.offset += c.view.MouseWheelDelta
			case tea.MouseButtonWheelUp:
				c.statsPanel.offset = max(0, c.statsPanel.offset-c.view.MouseWheelDelta)
			}

		default:
			cmd = c.mouse(m)
		}
	case terminal.ClipboardResult:
		c.pasting = false
		if m.Err != nil {
			c.add("! Clipboard: " + m.Err.Error())
		} else if m.Image != "" {
			input := strings.TrimSpace(c.editor.Value())

			command, _, _ := strings.Cut(input, " ")
			if c.picker != "" || c.agent.Session().Alias == "" || (IsSlashCommand(command) && command != "/queue" && command != "/steer") {
				c.add("Paste screenshots into a message, not a command")
			} else if len(c.images) >= maxImages {
				c.add("Up to 4 images per message")
			} else {
				c.images = append(c.images, m.Image)
			}
		} else {
			cmd = c.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(m.Text), Paste: true})
		}

		if result := c.pendingHandoff; result != nil {
			c.pendingHandoff = nil
			c.finishHandoff(*result)
		}
	case lineFlashDone:
		if c.flash == m.flash {
			c.flash = nil
		}
	case *briefNotice:
		if c.toast == m {
			c.toast = nil
		}
	case clipboardCopied:
		text := "Copied to clipboard"
		if m.viaTerminal {
			text = "Sent to terminal clipboard"
		}

		if c.statsPanel != nil && c.statsPanel.tools != nil {
			c.statsPanel.tools.notice = text
		} else {
			cmd = c.showNotice(text)
		}
	case pasteError:
		if c.statsPanel != nil && c.statsPanel.tools != nil {
			c.statsPanel.tools.notice = "Clipboard unavailable"
		} else {
			c.add("! Clipboard: " + m.err.Error())
		}
	case tea.KeyMsg:
		c.returnToChat(time.Now())
		c.flash = nil
		c.lineClick = lineClick{}
		c.drag = nil
		cmd = c.key(m)
	default:
		before := c.editor.Value()

		c.editor, cmd = c.editor.Update(msg)
		if before != c.editor.Value() {
			c.suggest()
		}
	}

	if wasDraftOnly && c.operation == idle {
		c.suggest()
	}

	switch msg.(type) {
	case tea.KeyMsg, editedDraft, terminal.ClipboardResult, result, handoffResult, refreshResult:
		c.draftDirty = true
	}

	if c.frame > 0 && c.editor.LineCount() > 1 {
		c.frame = 0
	}

	if c.statsPanel != nil && c.cancel == nil && c.statsPanel.contextPanel == nil {
		c.loadStatusTab()
	}

	// A key can arrive between the agent's steering check and Bash launch.
	// The next pulse covers that gap without a separate timer.
	switch msg.(type) {
	case tea.KeyMsg, tick:
		if c.cfg.UI.BackgroundOnSteer && c.operation == answering && !c.stopping {
			job, children := c.steer.detachPending(c.tasks, c.agent)
			if job != 0 {
				cmd = tea.Batch(cmd, c.showNotice(fmt.Sprintf("Background job %d · /jobs", job)))
			}

			if children != 0 {
				cmd = tea.Batch(cmd, c.showNotice(fmt.Sprintf("Moved to background: %d · /agents", children)))
			}
		}
	}

	if c.tasks != nil || c.agent.Children() != nil {
		if c.taskReady && c.cancel == nil && !c.quitAfterTurn && c.activeOverlay() == noOverlay && !c.pasting && c.editIndex == 0 && c.picker == "" && len(c.menu) == 0 && len(c.queue) == 0 {
			if r, ok := msg.(result); ok && r.err != nil {
				c.taskReady = false
				if c.tasks != nil && len(c.tasks.Events()) > 0 || len(c.agent.ChildEvents()) > 0 {
					c.add("Background events not sent · inspect /jobs or /agents")
				}
			} else if _, key := msg.(tea.KeyMsg); !key || cmd == nil {
				cmd = tea.Batch(cmd, c.deliverTasks())
			}
		}

		if listen := c.listenChildren(); listen != nil {
			cmd = tea.Batch(cmd, listen)
		}

		if listen := c.listenTasks(); listen != nil {
			cmd = tea.Batch(cmd, listen)
		}
	}

	c.refreshQueuePicker()
	c.layout()

	if c.ibis != nil {
		if c.ibis.draining && !c.ibisFits() {
			cmd = tea.Batch(cmd, c.endIbis(ibisComplete))
			c.layout()
		} else if tick := c.scheduleIbis(); tick != nil {
			cmd = tea.Batch(cmd, tick)
		}
	}

	return c, tea.Batch(cmd, c.schedulePulse())
}

type briefNotice struct{ text string }

func (c *chat) showNotice(text string) tea.Cmd {
	notice := &briefNotice{text}
	c.toast = notice

	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return notice })
}
