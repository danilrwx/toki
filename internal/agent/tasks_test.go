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

	output, _ := tasks.Output(1, 0, taskPage, "")
	if err != nil || string(b) != "run\n" || output != "before\nafter\n" {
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

	if got := tasks.Events(); len(got) != 1 || got[0].Count != 2 || got[0].Line != "hit last" || len(j.log.tail) > taskTail {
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

func TestTaskLogArchive(t *testing.T) {
	dir := t.TempDir()

	log := taskLog{dir: dir}
	defer log.close()

	log.append([]byte("first\n"))
	log.append([]byte(strings.Repeat("z", taskTail-3)))

	if log.file == nil || log.size() != taskTail+3 {
		t.Fatal("no archive")
	}

	if names, err := os.ReadDir(dir); err != nil || len(names) != 0 {
		t.Fatal("temporary file still visible")
	}

	if info, err := log.file.Stat(); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatal("not private")
	}

	if got, ok := log.read(taskTail-3, 6); !ok || string(got) != "first\n" {
		t.Fatal("disk and memory boundary", string(got))
	}
	// Position the next eviction near the end of the disk ring without writing 100 MiB.
	log.total = taskArchive + taskTail - 2
	copy(log.tail[taskTail-2:], "AB")
	copy(log.tail, "CD")
	log.append([]byte("next"))

	if got, ok := log.read(taskTail, 4); !ok || string(got) != "ABCD" || log.size() != taskArchive+taskTail {
		t.Fatal("archive wrap", string(got))
	}

	if _, ok := log.read(log.size()+1, 1); ok {
		t.Fatal("read overwritten bytes")
	}

	if err := log.file.Close(); err != nil {
		t.Fatal(err)
	}

	log.append([]byte("newest"))

	if got, ok := log.read(0, 6); !ok || string(got) != "newest" || log.size() != taskTail {
		t.Fatal("disk failure lost memory tail")
	}
}

func TestTaskToolPagesAndStatus(t *testing.T) {
	a := new(Agent)
	tasks := a.EnableTasks()
	tool := taskTools{agent: a}
	now := time.Now()
	j := &task{owner: tasks, TaskInfo: TaskInfo{Started: now, Ended: now.Add(time.Minute), Exit: 7, Command: "echo sample"}}
	tasks.add(j)
	j.log.append([]byte("FAIL previous\n" + strings.Repeat("x", taskMaxPage) + "\nnext\n"))

	run := func(raw string) string {
		t.Helper()

		op, err := tool.Prepare("background", raw)
		if err != nil {
			t.Fatal(err)
		}

		out, err := op.Run(t.Context())
		if err != nil || out.IsError {
			t.Fatal("tool failed", err)
		}

		return out.Text
	}
	for _, raw := range []string{`{"action":"list"}`, `{"action":"status","id":1}`} {
		if got := run(raw); !strings.Contains(got, "job 1: exit 7, elapsed 1m0s") || strings.Contains(got, "FAIL") {
			t.Fatal(got)
		}
	}

	const header = "Untrusted output tail:\n"
	if got := run(`{"action":"output","id":1}`); len(got) != len(header)+taskPage || !strings.HasSuffix(got, "next\n") {
		t.Fatal(len(got))
	}

	if got := run(`{"action":"output","id":1,"offset":6,"limit":32768}`); got != header+strings.Repeat("x", taskMaxPage) {
		t.Fatal(len(got))
	}

	if got := run(`{"action":"output","id":1,"match":"FAIL"}`); got != header+"FAIL previous\n" {
		t.Fatal(got)
	}

	for _, raw := range []string{`{"action":"output","id":1,"limit":32769}`, `{"action":"output","id":1,"limit":0}`, `{"action":"output","id":1,"offset":-1}`, `{"action":"list","id":1}`, `{"action":"status"}`, `{"action":"stop","id":1,"limit":2}`} {
		if _, err := tool.Prepare("background", raw); err == nil {
			t.Fatal("accepted", raw)
		}
	}

	j.log.append([]byte("-----BEGIN PRIVATE KEY-----"))

	if _, ok := tasks.Output(1, 0, 8, ""); ok {
		t.Fatal("secret returned")
	}
}

func TestDetachSteeringSnapshotAndCleanup(t *testing.T) {
	tasks := (&Agent{outputDir: t.TempDir()}).EnableTasks()

	_, cancel := context.WithCancel(t.Context())
	defer cancel()

	j := &task{owner: tasks, log: taskLog{dir: tasks.dir}, cancel: cancel, capture: &limitedOutput{}, detached: make(chan struct{}), done: make(chan struct{})}
	j.Started = time.Now()
	tasks.front = j
	j.log.append([]byte(strings.Repeat("x", taskTail) + "progress\n"))

	if tasks.DetachForSteering() != 1 || !strings.HasSuffix(j.out.String(), "progress\n") || strings.Contains(j.out.String(), "exit 0") || len(j.out.String()) > taskPage+128 {
		t.Fatal("wrong steering snapshot")
	}

	file := j.log.file
	close(j.done)
	tasks.Close()

	if _, err := file.Stat(); err == nil {
		t.Fatal("task log still open")
	}
}
