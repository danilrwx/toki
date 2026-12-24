// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Only the coordinator publishes snapshots. A child owns its own Session.
type ChildInfo struct {
	ID                               int
	Task, Model, Complexity, Binding string
	Started, Ended                   time.Time
	Background, Failed, Stopped      bool
	Interrupted                      bool   `json:",omitempty"`
	Result                           string `json:",omitempty"`
	Usage                            Usage  `json:"-"`
}

type childJob struct {
	live      *Agent
	info      ChildInfo
	cancel    context.CancelFunc
	done      chan struct{}
	detached  chan struct{}
	delivered bool
}

type Children struct {
	mu                  sync.Mutex
	jobs                []*childJob
	root                string
	next, active, limit int
	closed              bool
	cancelParent        context.CancelFunc
	changed             chan struct{}
	wake                chan struct{}
	wg                  sync.WaitGroup
}

// Register the parent writer before its first checkpoint. Closing the session
// cancels it and waits for its final journal commit as well as all children.
func (p *Children) startTurn(ctx context.Context) (context.Context, func(), error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return nil, nil, context.Canceled
	}

	if p.cancelParent != nil {
		return nil, nil, errors.New("turn already running")
	}

	ctx, cancel := context.WithCancel(ctx)
	p.cancelParent = cancel
	p.wg.Add(1)

	return ctx, func() {
		cancel()
		p.mu.Lock()
		p.cancelParent = nil
		p.mu.Unlock()
		p.wg.Done()
	}, nil
}

func (a *Agent) Children() *Children { return a.session.children }
func (a *Agent) SetInteractive()     { a.interactive = true }
func (a *Agent) ReloadInstructions(text string) {
	a.instructions = text
	a.AddSkill(text)
}

func (a *Agent) SetDelegation(d Delegation) {
	a.delegation = d

	s := a.session
	if s.dir == "" || s.childID != 0 {
		return
	}

	if s.children == nil {
		pool := &Children{root: filepath.Join(s.dir, "agents"), changed: make(chan struct{}), wake: make(chan struct{}, 1)}
		pool.restore(s)
		s.children = pool
	}

	p := s.children
	p.mu.Lock()
	defer p.mu.Unlock()

	if d.Enabled {
		for _, j := range p.jobs {
			if !j.delivered && j.info.Background && !j.info.Ended.IsZero() && j.info.Binding == s.Binding {
				p.signal()
				break
			}
		}
	}

	p.limit = max(1, d.Parallel)
	p.notify()
}

func (p *Children) notify() { close(p.changed); p.changed = make(chan struct{}) }
func (p *Children) signal() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *Children) Wake() <-chan struct{} {
	if p == nil {
		return nil
	}

	return p.wake
}

func (p *Children) close() {
	p.mu.Lock()

	p.closed = true
	if p.cancelParent != nil {
		p.cancelParent()
	}

	p.notify()
	p.signal()

	for _, j := range p.jobs {
		if j.cancel != nil {
			j.cancel()
		}
	}
	p.mu.Unlock()
	p.wg.Wait()
}

func (p *Children) Stop(id int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, j := range p.jobs {
		if j.info.ID == id && j.cancel != nil {
			j.cancel()
			return true
		}
	}

	return false
}

func (p *Children) acquire(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	for p.active >= p.limit && !p.closed {
		changed := p.changed
		p.mu.Unlock()

		select {
		case <-ctx.Done():
			p.mu.Lock()
			return ctx.Err()
		case <-changed:
		}

		p.mu.Lock()
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if p.closed {
		return context.Canceled
	}

	p.active++

	return nil
}

func (p *Children) release() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.active--
	p.notify()
}

// Running excludes children waiting for a parallelism slot.
func (p *Children) Running() int {
	if p == nil {
		return 0
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	return p.active
}

func (p *Children) List() []ChildInfo {
	if p == nil {
		return nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	list := make([]ChildInfo, 0, len(p.jobs))
	for _, j := range p.jobs {
		info := j.info
		if j.live != nil {
			info.Usage = j.live.Stats().Total
		}

		list = append(list, info)
	}

	return list
}

func (p *Children) snapshot(j *childJob) ChildInfo {
	p.mu.Lock()
	defer p.mu.Unlock()

	return j.info
}

func (p *Children) Transcript(id int) []Entry {
	s := Session{dir: filepath.Join(p.root, fmt.Sprintf("a%d", id))}
	if s.loadMeta() != nil {
		return nil
	}

	if s.Offset > 0 {
		if err := s.scan(func(m message) bool { s.Messages = append(s.Messages, m); return true }); err != nil {
			return nil
		}
	}

	s.restoreCommands()

	var out []Entry

	s.WalkTranscript(true, func(e Entry) bool { out = append(out, e); return true })

	return out
}

func (p *Children) restore(parent *Session) {
	delivered := map[int]bool{}

	for _, m := range parent.Messages {
		if m.Finished != nil && m.Finished.ChildID > 0 {
			p.next = max(p.next, m.Finished.ChildID)
		}

		for _, id := range m.ChildEvents {
			p.next = max(p.next, id)
			delivered[id] = true
		}
	}

	entries, err := os.ReadDir(p.root)
	if err != nil {
		return
	}

	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "a") {
			continue
		}

		id, err := strconv.Atoi(entry.Name()[1:])
		if err != nil || id < 1 || entry.Name() != fmt.Sprintf("a%d", id) {
			continue
		}

		p.next = max(p.next, id)

		s := Session{dir: filepath.Join(p.root, entry.Name())}
		if s.loadMeta() != nil || s.Child == nil || s.Child.ID != id {
			continue
		}

		info := *s.Child

		info.Usage = s.Total
		if info.Ended.IsZero() {
			info.Failed = true
			info.Interrupted = true
			info.Ended = info.Started
			info.Result = "Interrupted. Verify effects before retrying."
		}

		p.jobs = append(p.jobs, &childJob{info: info, delivered: delivered[id]})
	}

	slices.SortFunc(p.jobs, func(x, y *childJob) int { return x.info.ID - y.info.ID })
}

// Delivery IDs are committed together with the parent input, before the request.
func (a *Agent) ChildEvents() []ChildInfo {
	p := a.Children()
	if p == nil || !a.delegation.Enabled {
		return nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	var events []ChildInfo

	for _, j := range p.jobs {
		if !j.delivered && j.info.Background && !j.info.Ended.IsZero() && j.info.Binding == a.session.Binding {
			events = append(events, j.info)
		}
	}

	return events
}

func (p *Children) acknowledge(ids []int) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, j := range p.jobs {
		if slices.Contains(ids, j.info.ID) && !j.info.Ended.IsZero() {
			j.delivered = true
		}
	}
}

func (a *Agent) DetachChild() int {
	p := a.Children()
	if p == nil || !a.delegation.Enabled || !a.agentBackground() {
		return 0
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	for _, j := range p.jobs {
		if j.cancel != nil && !j.info.Background {
			j.info.Background = true
			close(j.detached)

			return j.info.ID
		}
	}

	return 0
}

func (a *Agent) launchChild(c *delegationCall) (*childJob, error) {
	p := a.Children()
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed || p.limit <= 0 {
		return nil, errors.New("agent pool unavailable")
	}

	p.next++
	info := ChildInfo{ID: p.next, Task: c.Task, Model: c.alias, Complexity: c.Complexity, Started: a.clock(), Binding: a.session.Binding, Background: c.Background}
	s := &Session{childID: info.ID, root: p.root, paths: a.session.paths}

	child, err := s.Start(c.model, c.alias, nil, c.instructions)
	if err != nil {
		s.Close()
		return nil, err
	}

	if c.history != nil {
		s.Messages = c.history
		s.inheritAffinity(a.session)
		s.ContextTokens = max(a.LastInput(), estimateTokens(s.Messages))
		s.Estimated = true

		s.PortableReplay = a.session.PortableReplay
	}

	s.Child = &info
	if err := s.save(); err != nil {
		s.Close()
		return nil, err
	}

	child.Configure(Settings{LoadSkills: a.loadSkills, AuthDir: a.authDir, Transport: a.transport, Bash: a.bashEnv, Cache: a.policy, Context: c.policy})
	child.now = a.now
	child.newTools = a.newTools
	child.remote = a.newTools()
	d := a.delegation
	child.requestLimit = d.Requests
	child.costLimit = d.MaxCost
	ctx, cancel := context.WithTimeout(context.Background(), d.Timeout)
	parentOutput := a.outputDir
	job := &childJob{live: child, info: info, done: make(chan struct{}), detached: make(chan struct{}), cancel: cancel}
	p.jobs = append(p.jobs, job)
	p.wg.Go(func() {
		defer cancel()

		var result string

		err := p.acquire(ctx)
		if err == nil {
			if c.history != nil {
				err = copyOutputsContext(ctx, parentOutput, child.outputDir)
			}

			if err == nil {
				result, err = child.turn(ctx, []Input{{Text: c.Task}}, nil, d.Requests, nil)
			}

			p.release()
		}

		info.Ended = child.clock()
		info.Usage = s.Total

		info.Failed = err != nil
		switch {
		case errors.Is(err, context.Canceled):
			info.Stopped = true
			result = "Agent cancelled. Verify any changes."
		case errors.Is(err, context.DeadlineExceeded):
			result = "Agent timed out. Verify any changes."
		case err != nil:
			result = "Agent failed. Check its transcript before retrying."
		case PossibleSecret(result):
			result = "Possible secret hidden. Inspect locally."
		case utf8.RuneCountInString(result) > 4*d.ResultTokens:
			result = recapClip(result, 4*d.ResultTokens) + "\n[Result truncated]"
		}

		info.Result = result

		p.mu.Lock()
		info.Background = job.info.Background
		// Freeze ownership before persisting completion. Detach can no longer win.
		job.cancel = nil
		p.mu.Unlock()

		s.Child = &info

		saveErr := s.save()
		if saveErr != nil {
			info.Failed = true
			info.Result = "Failed to save agent result."
			s.Child = &info
			_ = s.save()
		}

		s.Close()
		p.mu.Lock()
		job.live = nil
		job.info = info
		close(job.done)

		if info.Background {
			p.signal()
		}
		p.mu.Unlock()
	})

	return job, nil
}
