// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

type TaskInfo struct {
	ID                       int
	Retained                 int64
	Command, Match           string
	Started, Ended           time.Time
	Exit                     int
	Stopped, Matched, Failed bool
}

type TaskEvent struct {
	ID, Count, Exit       int
	Line                  string
	Done, Monitor, Failed bool
}

// The writer and the process waiter never touch the session or the UI.
type Tasks struct {
	mu     sync.Mutex
	closed bool
	next   int
	jobs   []*task
	front  *task
	wake   chan struct{}
	dir    string
}

type task struct {
	TaskInfo
	owner          *Tasks
	cancel         context.CancelFunc
	done, detached chan struct{}
	log            taskLog
	partial        []byte
	once, skip     bool
	matches        int
	line           string
	pending        bool
	out            shellOutput
	err            error
	capture        *limitedOutput
}

func (a *Agent) DisableTasks() {
	if a.tasks != nil {
		a.tasks.Close()
		a.tasks = nil
	}
}

func (a *Agent) EnableTasks() *Tasks {
	a.tasks = &Tasks{dir: a.outputDir, wake: make(chan struct{}, 1)}
	return a.tasks
}

func (t *Tasks) signal() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

func (t *Tasks) Wake() <-chan struct{} { return t.wake }

func (j *task) match() {
	if !j.skip && !j.Stopped && !j.Matched && bytes.Contains(j.partial, []byte(j.Match)) {
		if PossibleSecret(string(j.partial)) {
			j.line = "[possible secret hidden]"
		} else {
			j.line = string(j.partial[:min(len(j.partial), 512)])
		}

		j.matches++
		j.owner.signal()

		if j.once {
			j.Matched = true
			j.cancel()
		}
	}

	j.partial = j.partial[:0]
	j.skip = false
}

func (j *task) Write(p []byte) (int, error) {
	t := j.owner
	t.mu.Lock()
	defer t.mu.Unlock()

	n := len(p)
	if j.capture != nil {
		_, _ = j.capture.Write(p)
	}

	j.log.append(p)

	if j.Match != "" {
		for len(p) > 0 {
			part, rest, found := bytes.Cut(p, []byte("\n"))
			if len(j.partial)+len(part) > 8192 {
				j.skip = true
			} else if !j.skip {
				j.partial = append(j.partial, part...)
			}

			if !found {
				break
			}

			j.match()

			p = rest
		}
	}

	return n, nil
}

func (t *Tasks) room() bool {
	active := 0

	for _, j := range t.jobs {
		if j.Ended.IsZero() {
			active++
		}
	}

	if active >= 4 {
		return false
	}

	if len(t.jobs) >= 24 {
		i := slices.IndexFunc(t.jobs, func(j *task) bool { return !j.Ended.IsZero() && !j.pending && j.matches == 0 })
		if i < 0 {
			return false
		}

		t.jobs[i].log.close()
		t.jobs = slices.Delete(t.jobs, i, i+1)
	}

	return true
}

func (t *Tasks) add(j *task) {
	t.next++
	j.ID = t.next
	t.jobs = append(t.jobs, j)
}

func (t *Tasks) launch(sh systemShell, command, filter string, once, foreground bool, env []string) (*task, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed || (!foreground && !t.room()) {
		return nil, errors.New("background task limit reached or session closed")
	}

	ctx, cancel := context.WithCancel(context.Background())

	j := &task{
		owner: t, log: taskLog{dir: t.dir},
		TaskInfo: TaskInfo{Command: command, Match: filter, Started: time.Now()},
		cancel:   cancel, once: once, done: make(chan struct{}), detached: make(chan struct{}),
	}
	if foreground {
		t.front = j
		j.capture = &limitedOutput{dir: sh.outputDir}
	} else {
		t.add(j)
	}

	sh.watch = j
	go func() {
		out, err := sh.Run(ctx, command, env)

		cancel()
		t.mu.Lock()
		defer t.mu.Unlock()
		defer close(j.done)

		if j.Match != "" && len(j.partial) > 0 {
			j.match()
		}

		j.Ended = time.Now()
		j.Exit = out.ExitCode

		j.Failed = err != nil && !j.Matched && !j.Stopped
		if j.capture != nil {
			t.front = nil

			j.log.close()

			if err != nil {
				j.capture.discard()
			} else {
				note := out.Text

				out.Text, out.Limited = j.capture.result()
				if note != "" {
					out.Text = note + out.Text
					out.Limited = true
				}

				out.Text = strings.ToValidUTF8(out.Text, "�")
				out.filteredBytes = max(0, int(j.capture.total)-len(out.Text))
			}

			j.out, j.err = out, err
		} else if !j.Stopped && !j.Matched {
			j.pending = true

			t.signal()
		}
	}()

	return j, nil
}

func (t *Tasks) foreground(ctx context.Context, sh systemShell, command string, env []string) (shellOutput, error) {
	if ctx.Err() != nil {
		return shellOutput{}, ctx.Err()
	}

	j, err := t.launch(sh, command, "", false, true, env)
	if err != nil {
		return shellOutput{}, err
	}

	select {
	case <-ctx.Done():
		t.mu.Lock()

		attached := j.ID == 0
		if attached {
			t.front = nil

			j.cancel()
		}
		t.mu.Unlock()

		if attached {
			<-j.done
		}

		return shellOutput{}, ctx.Err()
	case <-j.done:
	case <-j.detached:
	}

	return j.out, j.err
}

func (t *Tasks) Detach() int { return t.detach(false) }

func (t *Tasks) DetachForSteering() int { return t.detach(true) }

func (t *Tasks) detach(steering bool) int {
	t.mu.Lock()
	defer t.mu.Unlock()

	j := t.front
	if j == nil || t.closed || !t.room() {
		return 0
	}

	t.front = nil

	j.capture.discard()
	j.capture = nil
	t.add(j)

	j.out = shellOutput{detached: true, Text: fmt.Sprintf("Background task %d started. Completion will be reported automatically.", j.ID)}
	if steering {
		j.out.Text += fmt.Sprintf(" Running for %s.", time.Since(j.Started).Round(time.Second))
		if text, ok := j.log.snapshot(0, false).page(taskPage, ""); ok && text != "" {
			j.out.Text += "\nUntrusted output tail:\n" + text
		}
	}

	close(j.detached)

	return j.ID
}

func (t *Tasks) Events() []TaskEvent {
	t.mu.Lock()
	defer t.mu.Unlock()

	var events []TaskEvent

	for _, j := range t.jobs {
		if j.pending || j.matches > 0 {
			events = append(events, TaskEvent{ID: j.ID, Count: j.matches, Line: j.line, Done: j.pending, Exit: j.Exit, Monitor: j.Match != "", Failed: j.Failed})
			j.pending = false
			j.matches = 0
			j.line = ""
		}
	}

	return events
}

// Running counts background processes without copying their output buffers.
func (t *Tasks) Running() (jobs, monitors int) {
	if t == nil {
		return 0, 0
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	for _, j := range t.jobs {
		if !j.Ended.IsZero() || j.Stopped || j.Matched || j.Failed {
			continue
		}

		if j.Match != "" {
			monitors++
		} else {
			jobs++
		}
	}

	return jobs, monitors
}

func (t *Tasks) List() []TaskInfo {
	t.mu.Lock()
	defer t.mu.Unlock()

	list := make([]TaskInfo, 0, len(t.jobs))
	for _, j := range t.jobs {
		v := j.TaskInfo
		v.Retained = j.log.size()
		list = append(list, v)
	}

	return list
}

// Output reads only the selected job; listing jobs never copies their logs.
func (t *Tasks) Output(id int, offset int64, limit int, match string) (string, bool) {
	if limit < 1 || limit > taskMaxPage {
		return "Invalid output limit.", false
	}

	t.mu.Lock()
	for _, j := range t.jobs {
		if j.ID == id {
			snap := j.log.snapshot(offset, match != "")
			t.mu.Unlock()

			return snap.page(limit, match)
		}
	}
	t.mu.Unlock()

	return "Task unavailable", false
}

func (t *Tasks) Stop(id int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	for _, j := range t.jobs {
		if j.ID == id && j.Ended.IsZero() {
			j.Stopped = true
			j.matches = 0
			j.cancel()

			return true
		}
	}

	return false
}

func (t *Tasks) Close() {
	t.mu.Lock()
	t.closed = true
	t.signal()

	jobs := slices.Clone(t.jobs)
	if t.front != nil {
		jobs = append(jobs, t.front)
	}

	for _, j := range jobs {
		j.cancel()
	}
	t.mu.Unlock()

	for _, j := range jobs {
		<-j.done
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	for _, j := range jobs {
		j.log.close()
	}
}
