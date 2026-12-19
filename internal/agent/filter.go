package agent

import (
	"io"
	"os"
	"path/filepath"
)

// Only shorten output when a later Bash call can still read the original.
func (a *Agent) preview(command, text string) string {
	folded := compact(command, text)
	if folded == text {
		return text
	}

	return a.withOriginal(text, folded)
}

func (a *Agent) mcpPreview(text string) string {
	if len(text) <= 48000 {
		return text
	}

	return a.withOriginal(text, text[:12000]+"\n[MCP result shortened]")
}

func (a *Agent) withOriginal(text, folded string) string {
	if a.outputDir == "" {
		return text
	}

	file, err := os.CreateTemp(a.outputDir, "*.log")
	if err != nil {
		return text
	}

	_, writeErr := io.WriteString(file, text)
	if closeErr := file.Close(); writeErr != nil || closeErr != nil {
		return text
	}

	return folded + "\n[Original: \"$TOKI_OUTPUT/" + filepath.Base(file.Name()) + "\"]\n"
}
