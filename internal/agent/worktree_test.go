// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProjectDirectory(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	git := func(dir string, args ...string) {
		t.Helper()

		cmd := exec.Command("git", args...)
		cmd.Dir = dir

		cmd.Env = []string{"HOME=" + root, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	mkdir := func(dir string) string {
		t.Helper()

		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}

		return dir
	}
	write := func(name, content string) {
		t.Helper()

		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(cwd, want string) {
		t.Helper()

		if got := projectDirectory(cwd); got != want {
			t.Errorf("projectDirectory(%q) = %q, want %q", cwd, got, want)
		}
	}

	primary := filepath.Join(root, "main repo")
	tree := filepath.Join(root, "feature")
	git(root, "init", primary)
	git(primary, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "initial")
	git(primary, "worktree", "add", "--detach", tree)
	nested := mkdir(filepath.Join(tree, "src", "pkg"))
	ordinary := mkdir(filepath.Join(primary, "src"))

	check(root, root)
	check(primary, primary)
	check(ordinary, ordinary)
	check(tree, primary)
	check(nested, primary)

	// A submodule or nested checkout must stop the search inside a worktree.
	git(tree, "-c", "protocol.file.allow=always", "submodule", "add", primary, "sub")
	sub := filepath.Join(tree, "sub")
	child := mkdir(filepath.Join(sub, "child"))
	check(sub, sub)
	check(child, child)
	git(tree, "init", "inner")
	inner := mkdir(filepath.Join(tree, "inner", "src"))
	check(inner, inner)

	marker := filepath.Join(tree, ".git")
	admin := filepath.Join(primary, ".git", "worktrees", "feature")
	pointer := "gitdir: ../main repo/.git/worktrees/feature\n"
	write(marker, pointer)
	write(filepath.Join(admin, "gitdir"), "../../../../feature/.git\n")
	check(nested, primary)

	// Copying another checkout's pointer does not register a new checkout.
	impostor := mkdir(filepath.Join(root, "copy"))
	write(filepath.Join(impostor, ".git"), pointer)
	check(impostor, impostor)
	write(filepath.Join(admin, "commondir"), "..\n")
	check(nested, nested)
	write(filepath.Join(admin, "commondir"), "../..\n")

	if err := os.Remove(filepath.Join(admin, "gitdir")); err != nil {
		t.Fatal(err)
	}

	check(nested, nested)
}
