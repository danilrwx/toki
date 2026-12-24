// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestSkillTool(t *testing.T) {
	a := new(Agent)
	a.SetServers(nil)

	const raw = `{"names":["review","team:check"]}`
	if _, err := a.turnTools().Prepare("skill", raw); err == nil {
		t.Fatal("skill enabled by default")
	}

	a.SetSkillLoader(func(names []string) (string, error) { return strings.Join(names, ","), nil })

	tools := a.turnTools()
	for _, bad := range []string{`{}`, `{"names":[]}`, `{"names":"foo"}`, `{"names":[null]}`, `{"names":["foo","../bar"]}`, `{"names":["foo"],"path":"bar"}`} {
		if _, err := tools.Prepare("skill", bad); err == nil {
			t.Fatal(bad)
		}
	}

	call, err := tools.Prepare("skill", raw)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := call.Run(ctx); err == nil {
		t.Fatal("ignored cancellation")
	}

	if result, err := call.Run(t.Context()); err != nil || result.Text != "review,team:check" {
		t.Fatal(result, err)
	}
}

func TestSkillCommand(t *testing.T) {
	ctx := t.Context()
	a := &Agent{shell: shellFunc(func(_ context.Context, cmd string, _ []string) (shellOutput, error) {
		return shellOutput{Text: "shell: " + cmd}, nil
	})}
	a.SetServers(nil)

	if out, err := a.bash(ctx, "skill review"); err != nil || out.Text != "shell: skill review" {
		t.Fatal(out, err)
	}

	a.SetBashEnv(BashEnv{SkillCommand: func(names []string) (string, error) {
		if strings.Join(names, ",") != "review,team:check" {
			return "partial", errors.New("unknown skill")
		}

		return "rules\nchecks", nil
	}})

	if _, err := a.turnTools().Prepare("skill", `{"names":["review"]}`); err == nil {
		t.Fatal("command enabled a separate tool")
	}

	if out, err := a.bash(ctx, " skill\treview team:check "); err != nil || out.String() != "exit 0\nrules\nchecks" {
		t.Fatal(out, err)
	}

	for _, cmd := range []string{"skill", "skill ../rules", "skill review && echo bad", "skill review; touch file", "skill review\nteam:check"} {
		if out, err := a.bash(ctx, cmd); err != nil || out.success() || strings.Contains(out.Text, "partial") {
			t.Fatal(cmd, out, err)
		}
	}

	if out, err := a.bash(ctx, "skills list"); err != nil || out.Text != "shell: skills list" {
		t.Fatal(out, err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	if _, err := a.bash(cancelled, "skill review"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSkillCommandOutputLimit(t *testing.T) {
	text := strings.Repeat("rule\n", outputLimit)
	a := &Agent{outputDir: t.TempDir()}
	a.SetBashEnv(BashEnv{SkillCommand: func([]string) (string, error) { return text, nil }})

	out, err := a.bash(t.Context(), "skill review")
	if err != nil || !out.Limited || len(out.Text)+out.filteredBytes != len(text) || !strings.Contains(out.Text, "$TOKI_OUTPUT/") {
		t.Fatal(err, out.Limited, out.filteredBytes)
	}
}
