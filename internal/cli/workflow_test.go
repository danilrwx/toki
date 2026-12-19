package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestPromptSearch(t *testing.T) {
	c := testChat(t)
	c.historyLoaded = true
	c.history = []string{"one", "second", "third"}
	c.pos = len(c.history)
	c.setInput("draft")
	c.key(tea.KeyMsg{Type: tea.KeyCtrlR})
	c.setInput("scnd")

	if len(c.menu) != 1 || !strings.Contains(c.View(), "second") {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.editor.Value() != "draft" {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyCtrlR})
	c.setInput("scnd")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.editor.Value() != "second" || c.cancel != nil {
		t.Fatal(c.View())
	}
}

func TestQueueOrder(t *testing.T) {
	c := testChat(t)

	_ = c.send("start")
	defer c.cancel()

	c.setInput("first")
	c.key(tea.KeyMsg{Type: tea.KeyCtrlQ})
	c.setInput("/queue second")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.steer.Len() != 0 || len(c.queue) != 2 || !strings.Contains(c.View(), "Queued: first") {
		t.Fatal(c.View())
	}

	c.setInput("steer")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})
	c.cancel()

	if c.continueWork(true) == nil || len(c.queue) != 2 || c.steer.Len() != 0 {
		t.Fatal("lost steering")
	}

	c.cancel()

	if c.continueWork(true) == nil || len(c.queue) != 1 || c.history[len(c.history)-1] != "first" {
		t.Fatal("not FIFO")
	}

	c.cancel()

	if c.continueWork(false) != nil || c.editor.Value() != "second" || len(c.queue) != 0 {
		t.Fatal("queued after error")
	}
}

func TestEditorFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prompt.md")
	if err := os.WriteFile(path, []byte("тест\r\nline\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	msg := readDraft(path, nil)
	if msg.err != nil || msg.text != "тест\nline" {
		t.Fatal(msg)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("temporary draft left behind")
	}
}
