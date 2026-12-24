// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitTask(t *testing.T, signal <-chan struct{}) {
	t.Helper()

	select {
	case <-signal:
	case <-time.After(4 * time.Second):
		t.Fatal("task timed out")
	}
}

func TestBackgroundDetach(t *testing.T) {
	tasks := new(Agent).EnableTasks()
	defer tasks.Close()

	dir := t.TempDir()
	shell := systemShell{dir: dir}
	result := make(chan shellOutput, 1)

	go func() {
		out, _ := tasks.foreground(t.Context(), shell, `echo run >> started; echo before; while [ ! -f release ]; do sleep .02; done; echo after >&2; exit 7`, []string{"PATH=/usr/bin:/bin"})
		result <- out
	}()

	deadline := time.Now().Add(3 * time.Second)

	for {
		if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("not running")
		}

		time.Sleep(time.Millisecond)
	}

	if tasks.Detach() != 1 || tasks.Detach() != 0 {
		t.Fatal("detach failed")
	}

	select {
	case out := <-result:
		if !strings.Contains(out.Text, "task 1") {
			t.Fatal(out)
		}
	case <-time.After(time.Second):
		t.Fatal("still blocked")
	}

	if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	waitTask(t, tasks.Wake())

	events := tasks.Events()
	if len(events) != 1 || events[0].Exit != 7 || !events[0].Done || events[0].Line != "" || len(tasks.Events()) != 0 {
		t.Fatal(events)
	}

	b, err := os.ReadFile(filepath.Join(dir, "started"))
	if err != nil || string(b) != "run\n" || tasks.List()[0].Output != "before\nafter\n" {
		t.Fatal(tasks.List())
	}
}

func TestBackgroundMonitor(t *testing.T) {
	jobs := new(Agent).EnableTasks()
	defer jobs.Close()

	sh := systemShell{dir: t.TempDir()}
	env := []string{"PATH=/usr/bin:/bin"}

	j, err := jobs.launch(sh, `echo ignored; echo ALERT; sleep 30`, "ALERT", false, false, env)
	if err != nil {
		t.Fatal(err)
	}

	waitTask(t, jobs.Wake())

	events := jobs.Events()
	if len(events) != 1 || events[0].Done || events[0].Line != "ALERT" {
		t.Fatal(events)
	}

	if !jobs.Stop(j.ID) {
		t.Fatal("not running")
	}

	waitTask(t, j.done)

	if len(jobs.Events()) != 0 {
		t.Fatal("stop generated a request")
	}

	once, err := jobs.launch(sh, `echo READY; echo READY; sleep 30`, "READY", true, false, env)
	if err != nil {
		t.Fatal(err)
	}

	waitTask(t, once.done)

	if got := jobs.Events(); len(got) != 1 || got[0].Count != 1 || got[0].Done {
		t.Fatal(got)
	}
}

func TestTaskLimitsAndShutdown(t *testing.T) {
	tasks := new(Agent).EnableTasks()
	defer tasks.Close()

	sh := systemShell{dir: t.TempDir()}

	env := []string{"PATH=/usr/bin:/bin"}
	for range 4 {
		if _, err := tasks.launch(sh, `sleep 30 & wait`, "absent", false, false, env); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := tasks.launch(sh, "true", "", false, false, env); err == nil {
		t.Fatal("limit ignored")
	}

	select {
	case <-tasks.Wake():
		t.Fatal("quiet monitor generated an event")
	case <-time.After(80 * time.Millisecond):
	}

	tasks.Close()

	for _, j := range tasks.List() {
		if j.Ended.IsZero() {
			t.Fatal("left running")
		}
	}

	out, err := tasks.foreground(context.Background(), sh, "echo bad", env)
	if err == nil {
		t.Fatal(out)
	}
}

func TestTaskStreamChunks(t *testing.T) {
	tasks := new(Agent).EnableTasks()
	j := &task{owner: tasks, TaskInfo: TaskInfo{Match: "hit"}}
	tasks.add(j)

	for _, part := range []string{strings.Repeat("x", taskTail*2), "\nignore\nhi", "t first\nhit last\n"} {
		_, _ = j.Write([]byte(part))
	}

	if got := tasks.Events(); len(got) != 1 || got[0].Count != 2 || got[0].Line != "hit last" || len(j.tail) > taskTail {
		t.Fatal(got)
	}
}

func TestRunningCounts(t *testing.T) {
	tasks := &Tasks{front: &task{}}
	for _, info := range []TaskInfo{
		{}, {Match: "watch"}, {Match: "watch", Matched: true}, {Stopped: true}, {Failed: true}, {Ended: time.Now()},
	} {
		tasks.add(&task{TaskInfo: info})
	}

	if jobs, monitors := tasks.Running(); jobs != 1 || monitors != 1 {
		t.Fatal(jobs, monitors)
	}

	pool := &Children{active: 1, jobs: []*childJob{{}, {}, {}}}
	if got := pool.Running(); got != 1 {
		t.Fatal(got)
	}
}
