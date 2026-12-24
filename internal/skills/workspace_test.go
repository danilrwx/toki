// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fixtureFile(t *testing.T, path, text string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceInstructions(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(home, "projects", "demo")

	cwd := filepath.Join(project, "pkg", "sub")
	for _, dir := range []string{home, filepath.Dir(project), project, filepath.Dir(cwd), cwd, filepath.Join(project, "other")} {
		fixtureFile(t, filepath.Join(dir, "AGENTS.md"), "rule-"+filepath.Base(dir))
	}

	fixtureFile(t, filepath.Join(project, ".git"), "gitdir: elsewhere")
	root := filepath.Join(home, ".config/toki/skills")

	text, err := Discover(root, home, cwd).Startup(nil)
	if err != nil {
		t.Fatal(err)
	}

	rest := text
	for _, rule := range []string{"rule-" + filepath.Base(home), "rule-demo", "rule-pkg", "rule-sub"} {
		_, after, ok := strings.Cut(rest, rule)
		if !ok {
			t.Fatalf("missing or out-of-order %s: %s", rule, text)
		}

		rest = after
	}

	if strings.Contains(text, "rule-other") || strings.Contains(text, "rule-projects") {
		t.Fatal(text)
	}

	text, err = Discover(root, home, home).Startup(nil)
	if err != nil || strings.Count(text, "rule-") != 1 {
		t.Fatal(text, err)
	}
}

func TestWorkspaceSkills(t *testing.T) {
	home := t.TempDir()
	cwd := filepath.Join(home, "project")

	root := filepath.Join(home, ".config/toki/skills")
	for path, body := range map[string]string{
		".skills/review":                          "global",
		".agents/skills/docs":                     "docs body",
		".config/toki/skills/test":                "managed",
		".config/toki/plugins/team/skills/review": "plugin",
		"project/.skills/review":                  "---\ndescription: >\n  Inspect\n  changes\n---\nreview body",
		"project/.agents/skills/test":             "shadow",
		"project/.agents/skills/check":            "check body",
	} {
		fixtureFile(t, filepath.Join(home, path, "SKILL.md"), body)
	}

	w := Discover(root, home, cwd)

	names, origins, err := w.AvailableInfo()
	if origins["review"].Description != "Inspect changes" || !origins["review"].Project || origins["team:review"].Plugin != "team" || origins["test"].Project || origins["docs"].Project {
		t.Fatal(origins)
	}

	if err != nil || !slices.Equal(names, []string{"check", "docs", "review", "team:review", "test"}) {
		t.Fatal(names, err)
	}

	text, err := w.Startup([]string{"test"})
	if err != nil || !strings.Contains(text, "Inspect changes") || !strings.Contains(text, "managed") || strings.Contains(text, "shadow") || strings.Contains(text, " body") {
		t.Fatal(text, err)
	}

	info, err := w.SkillInfo("review")
	if err != nil || info.Source != filepath.Join(cwd, ".skills/review/SKILL.md") || info.Commit != "" {
		t.Fatal(info, err)
	}

	text, err = w.Instructions([]string{"review"})
	if err != nil || !strings.Contains(text, "review body") || strings.Contains(text, "global") {
		t.Fatal(text, err)
	}
}

func TestWorkspaceSkipsLinks(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	fixtureFile(t, filepath.Join(home, "private/review/SKILL.md"), "private")

	for name, target := range map[string]string{"AGENTS.md": "private/review/SKILL.md", ".skills": "private"} {
		if err := os.Symlink(filepath.Join(home, target), filepath.Join(cwd, name)); err != nil {
			t.Fatal(err)
		}
	}

	text, err := Discover(filepath.Join(home, ".config/toki/skills"), home, cwd).Startup(nil)
	if err != nil || strings.Contains(text, "private") || strings.Contains(text, "review") {
		t.Fatal(text, err)
	}
}

func TestWorkspaceDoesNotLoadNestedContent(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()

	w := Discover(filepath.Join(home, ".config/toki/skills"), home, dir)
	if s, err := w.Startup(nil); err != nil || s != "" {
		t.Fatal("empty workspace added context", err)
	}

	fixtureFile(t, filepath.Join(dir, "pkg", "AGENTS.md"), "nested policy")

	if s, err := w.Startup(nil); err != nil || s != "" {
		t.Fatal("nested content changed the prefix", err)
	}
}

func TestLinkedInstructionsAndSkills(t *testing.T) {
	home, project, shared := t.TempDir(), t.TempDir(), t.TempDir()
	root := filepath.Join(home, ".config/toki/skills")
	link := func(target, path string) {
		t.Helper()

		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}

	fixtureFile(t, filepath.Join(shared, "rules"), "home rule")
	fixtureFile(t, filepath.Join(shared, "foo/SKILL.md"), "---\ndescription: foo description\n---\nfoo body")
	fixtureFile(t, filepath.Join(project, "rules"), "project rule")
	fixtureFile(t, filepath.Join(project, "bar/SKILL.md"), "bar body")
	link(filepath.Join(shared, "rules"), filepath.Join(home, "AGENTS.md"))
	link("rules", filepath.Join(project, "AGENTS.md"))
	link(filepath.Join(shared, "foo"), filepath.Join(root, "foo"))
	link("../../bar/SKILL.md", filepath.Join(project, ".skills/bar/SKILL.md"))
	link(filepath.Join(shared, "foo"), filepath.Join(project, ".agents/skills/external"))
	link("broken", filepath.Join(root, "broken"))
	link("loop", filepath.Join(root, "loop"))
	w := Discover(root, home, project)

	text, err := w.Startup([]string{"bar"})
	if err != nil || !strings.Contains(text, "home rule") || !strings.Contains(text, "project rule") || !strings.Contains(text, "bar body") || !strings.Contains(text, "foo description") || strings.Contains(text, "foo body") {
		t.Fatal(text, err)
	}

	if names, err := w.Available(); err != nil || !slices.Equal(names, []string{"bar", "foo"}) {
		t.Fatal(names, err)
	}

	link(shared, filepath.Join(filepath.Dir(root), "shared"))

	if text, err := w.Instructions([]string{"external"}); err != nil || !strings.Contains(text, "foo body") {
		t.Fatal(text, err)
	}

	if _, err := Remove(root, []string{"foo"}); err == nil {
		t.Fatal("removed linked skill")
	}

	if text, err := w.Instructions([]string{"foo"}); err != nil || !strings.Contains(text, "foo body") {
		t.Fatal(text, err)
	}
}

func TestDiscoveryModes(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "skills")
	fixtureFile(t, filepath.Join(home, "AGENTS.md"), "mandatory")
	fixtureFile(t, filepath.Join(root, "first/SKILL.md"), "---\nsummary: brief\ndescription: original description\n---\nprivate body")
	fixtureFile(t, filepath.Join(root, "second/SKILL.md"), "---\ndescription: "+strings.Repeat("дело ", 80)+"\n---\nprivate body")
	fixtureFile(t, filepath.Join(root, "chosen/SKILL.md"), "explicit body")

	w := Discover(root, home, home)
	for _, mode := range []string{"", "compact", "names", "full"} {
		w.SetDiscovery(mode)

		text, err := w.Startup([]string{"chosen"})
		if err != nil || !strings.Contains(text, "mandatory") || !strings.Contains(text, "explicit body") || strings.Contains(text, "private body") || !strings.Contains(text, "- first") {
			t.Fatal(text, err)
		}

		compact := mode == "" || mode == "compact"
		if strings.Contains(text, "brief") != compact || strings.Contains(text, "…") != compact || strings.Contains(text, "original description") != (mode == "full") || strings.Contains(text, "$TOKI_SKILLS") != (mode != "full") || strings.Contains(text, "дело") != (mode != "names") {
			t.Fatal(text)
		}
	}

	_, info, err := w.AvailableInfo()
	if err != nil || info["first"].Description != "original description" {
		t.Fatal(info, err)
	}
}

func TestCatalogGenerations(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	root := filepath.Join(home, "skills")
	fixtureFile(t, filepath.Join(home, "plugins/team/skills/test/SKILL.md"), "plugin")
	fixtureFile(t, filepath.Join(project, ".skills/test/SKILL.md"), "project")

	if err := os.Symlink(home, filepath.Join(project, ".skills/outside")); err != nil {
		t.Fatal(err)
	}

	fixtureFile(t, filepath.Join(home, "SKILL.md"), "outside")

	var catalogs Catalogs

	t.Cleanup(func() { _ = catalogs.Close() })

	prepare := func(dir string) string {
		w, err := catalogs.Prepare(Discover(root, home, dir), "compact")
		if err != nil {
			t.Fatal(err)
		}

		if st, err := os.Stat(w.SkillDir); err != nil || st.Mode().Perm() != 0o700 {
			t.Fatal(st, err)
		}

		return w.SkillDir
	}
	first := prepare(project)
	other := prepare(t.TempDir())
	fixtureFile(t, filepath.Join(root, "test/SKILL.md"), "installed")

	next := prepare(project)
	read := func(dir, name, want string) {
		data, err := os.ReadFile(filepath.Join(dir, name, "SKILL.md"))
		if err != nil || string(data) != want {
			t.Fatal(name, string(data), err)
		}
	}
	read(first, "test", "project")
	read(other, "test", "plugin")
	read(next, "test", "installed")
	read(next, "team:test", "plugin")

	if _, err := os.Lstat(filepath.Join(first, "outside")); !os.IsNotExist(err) {
		t.Fatal(err)
	}

	if err := catalogs.Close(); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{first, other, next} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal(dir, err)
		}
	}

	read(root, "test", "installed")
}

func TestPluginSkillPreferences(t *testing.T) {
	home := t.TempDir()
	discover := func() Workspace { return Discover(filepath.Join(home, "skills"), home, home) }

	for _, path := range []string{"alpha/skills/test", "alpha/skills/solo", "beta/skills/test"} {
		fixtureFile(t, filepath.Join(home, "plugins", path, "SKILL.md"), path)
	}

	var catalogs Catalogs
	defer func() { _ = catalogs.Close() }()

	old, err := catalogs.Prepare(discover(), "full")
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"test", "solo"} {
		if err := old.SetDisabled("alpha", name, true); err != nil {
			t.Fatal(err)
		}
	}

	w, err := catalogs.Prepare(discover(), "full")
	if err != nil {
		t.Fatal(err)
	}

	if names, err := w.Available(); err != nil || !slices.Equal(names, []string{"test"}) {
		t.Fatal(names, err)
	}

	if text, err := w.Startup(nil); err != nil || strings.Contains(text, "alpha") || !strings.Contains(text, "beta") {
		t.Fatal(text, err)
	}

	for _, name := range []string{"alpha:test", "alpha:solo", "solo"} {
		if _, err := w.Instructions([]string{name}); err == nil {
			t.Fatal(name)
		}

		if _, err := os.Lstat(filepath.Join(w.SkillDir, name)); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}

		if _, err := os.Stat(filepath.Join(old.SkillDir, name, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
	}

	for _, name := range []string{"beta:test", "test"} {
		if b, err := os.ReadFile(filepath.Join(w.SkillDir, name, "SKILL.md")); err != nil || string(b) != "beta/skills/test" {
			t.Fatal(name, err)
		}
	}

	if err := w.SetDisabled("alpha", "test", false); err != nil {
		t.Fatal(err)
	}

	if names, err := discover().Available(); err != nil || !slices.Equal(names, []string{"alpha:test", "beta:test"}) {
		t.Fatal(names, err)
	}
}

func TestSkillLoadCatalog(t *testing.T) {
	home := t.TempDir()
	fixtureFile(t, filepath.Join(home, "plugins/team/skills/review/SKILL.md"), "rules")
	fixtureFile(t, filepath.Join(home, ".skills/check/SKILL.md"), "checks")

	var catalogs Catalogs
	defer func() { _ = catalogs.Close() }()

	w, err := catalogs.Prepare(Discover(filepath.Join(home, "skills"), home, home), "compact")
	if err != nil {
		t.Fatal(err)
	}

	w.Tool = true
	if text, err := w.Startup(nil); err != nil || !strings.Contains(text, "skill tool") || strings.Contains(text, "run cat") {
		t.Fatal(text, err)
	}

	for _, name := range []string{"review", "team:review"} {
		if text, err := w.Load([]string{name, "check"}); err != nil || !strings.Contains(text, "rules\ncheck:\nchecks") {
			t.Fatal(text, err)
		}
	}

	w.Tool, w.Command = false, true
	if text, err := w.Startup(nil); err != nil || !strings.Contains(text, "skill NAME [NAME...]") || strings.Contains(text, "run cat") {
		t.Fatal(text, err)
	}

	fixtureFile(t, filepath.Join(home, "plugins/other/skills/review/SKILL.md"), "other")

	if text, err := w.Load([]string{"check", "review"}); err == nil || text != "" {
		t.Fatal("accepted newly ambiguous alias", text, err)
	}

	if text, err := w.Load([]string{"team:review"}); err != nil || text != "rules" {
		t.Fatal(text, err)
	}

	if err := w.SetDisabled("team", "review", true); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"review", "team:review", "../check", "missing"} {
		if text, err := w.Load([]string{"check", name}); err == nil || text != "" {
			t.Fatal(name, text, err)
		}
	}
}
