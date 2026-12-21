// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

// A repeat run must not overwrite or append to a previously imported chat.
type importedChats map[string]map[string]bool

func (paths appPaths) importChats(ctx context.Context, source string, out io.Writer) error {
	var root string

	switch source {
	case "pi":
		root = filepath.Join(cmp.Or(os.Getenv("PI_CODING_AGENT_DIR"), filepath.Join(paths.Home, ".pi", "agent")), "sessions")
	case "claude":
		root = filepath.Join(cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(paths.Home, ".claude")), "projects")
	case "codex":
		root = filepath.Join(cmp.Or(os.Getenv("CODEX_HOME"), filepath.Join(paths.Home, ".codex")), "sessions")
	default:
		return errors.New("usage: tk import pi|claude|codex")
	}

	if strings.HasPrefix(root, "~/") {
		root = filepath.Join(paths.Home, root[2:])
	}

	if !filepath.IsAbs(root) {
		root = filepath.Join(paths.Project, root)
	}

	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	} else if !os.IsNotExist(err) {
		return err
	}

	seen := make(importedChats)
	added, duplicates, skipped := 0, 0, 0

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		if err != nil {
			if path == root && os.IsNotExist(err) {
				return nil
			}

			skipped++

			return nil
		}

		if d.IsDir() {
			if d.Name() == "subagents" {
				return filepath.SkipDir
			}

			return nil
		}

		if !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".jsonl") || strings.HasPrefix(d.Name(), "agent-") {
			return nil
		}

		id, err := paths.importFile(ctx, source, path, seen)
		switch {
		case err != nil:
			skipped++
		case id == "":
			duplicates++
		default:
			added++
		}

		return ctx.Err()
	})
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(out, "%s: %d imported, %d already imported, %d skipped\n", source, added, duplicates, skipped)

	return err
}

// Encoded directory names lose distinctions such as /a/b and /a-b.
// Never reverse them or fall back to the directory running tk import.
type sourceSession struct{ id, cwd, turnCWD string }

func claudeProject(path, id string) string {
	index := filepath.Join(filepath.Dir(path), "sessions-index.json")

	info, err := os.Lstat(index)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return ""
	}

	f, err := os.Open(index)
	if err != nil {
		return ""
	}

	defer func() { _ = f.Close() }()

	var data struct {
		Entries []struct{ SessionID, ProjectPath string }
	}
	if json.NewDecoder(io.LimitReader(f, 16<<20)).Decode(&data) != nil {
		return ""
	}

	for _, entry := range data.Entries {
		if entry.SessionID == id {
			return entry.ProjectPath
		}
	}

	return ""
}

func (paths appPaths) importFile(ctx context.Context, source, path string, seen importedChats) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}

	if !info.Mode().IsRegular() {
		return "", errors.New("expected a regular JSONL file")
	}

	f, err := os.Open(path)
	if err != nil {
		return "", err
	}

	defer func() { _ = f.Close() }()

	var meta sourceSession

	messages, err := readConversation(ctx, source, f, &meta)
	if err != nil {
		return "", err
	}

	cwd := cmp.Or(meta.cwd, meta.turnCWD)
	if source == "claude" && cwd == "" {
		cwd = claudeProject(path, cmp.Or(meta.id, strings.TrimSuffix(filepath.Base(path), ".jsonl")))
	}

	if !filepath.IsAbs(cwd) {
		return "", errors.New("missing project directory")
	}

	project, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return "", err
	}

	dir, err := os.Stat(project)
	if err != nil || !dir.IsDir() {
		return "", errors.New("unavailable project directory")
	}

	s, err := agent.OpenSessionAt(paths.Home, project, false)
	if err != nil {
		return "", err
	}
	defer s.Close()

	key := fmt.Sprintf("%x", sha256.Sum256([]byte(source+":"+cmp.Or(meta.id, filepath.Base(path)))))

	if seen[project] == nil {
		list, err := s.List()
		if err != nil {
			return "", err
		}

		seen[project] = map[string]bool{}
		for _, chat := range list {
			seen[project][chat.ImportID] = true
		}
	}

	if seen[project][key] {
		return "", nil
	}

	if err := s.ImportConversation(key, messages); err != nil {
		return "", err
	}

	seen[project][key] = true

	return s.ID(), nil
}

func readConversation(ctx context.Context, source string, r io.Reader, session *sourceSession) ([]agent.ImportedMessage, error) {
	scan := bufio.NewScanner(r)
	scan.Buffer(nil, 16<<20)

	var messages []agent.ImportedMessage

	size := 0

	for line := 1; scan.Scan(); line++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		raw := bytes.TrimSpace(scan.Bytes())
		if len(raw) == 0 {
			continue
		}

		var record struct {
			Type, Cwd, ID, SessionID string
			IsSidechain, IsMeta      bool
			Payload, Message         json.RawMessage
		}
		if !utf8.Valid(raw) || json.Unmarshal(raw, &record) != nil || record.Type == "" {
			return nil, fmt.Errorf("invalid JSONL record at line %d", line)
		}

		var (
			role    string
			content json.RawMessage
		)

		if source == "codex" {
			// Use UI events, not response_item copies containing injected instructions.
			if record.Type == "session_meta" || record.Type == "turn_context" {
				var meta struct{ ID, Cwd string }
				if json.Unmarshal(record.Payload, &meta) != nil {
					return nil, fmt.Errorf("invalid Codex metadata at line %d", line)
				}

				if record.Type == "session_meta" {
					session.id = cmp.Or(session.id, meta.ID)
					session.cwd = cmp.Or(session.cwd, meta.Cwd)
				} else {
					session.turnCWD = cmp.Or(session.turnCWD, meta.Cwd)
				}

				continue
			}

			if record.Type != "event_msg" {
				continue
			}

			var payload struct {
				Type    string
				Message json.RawMessage
			}
			if json.Unmarshal(record.Payload, &payload) != nil {
				return nil, fmt.Errorf("invalid Codex event at line %d", line)
			}

			switch payload.Type {
			case "user_message":
				role = "user"
			case "agent_message":
				role = "assistant"
			default:
				continue
			}

			content = payload.Message
		} else {
			if source == "pi" {
				if record.Type == "session" {
					session.id = cmp.Or(session.id, record.ID)
					session.cwd = cmp.Or(session.cwd, record.Cwd)
				}

				if record.Type != "message" {
					continue
				}
			} else {
				if record.IsMeta || record.IsSidechain || record.Type != "user" && record.Type != "assistant" {
					continue
				}

				session.id = cmp.Or(session.id, record.SessionID)
				session.cwd = cmp.Or(session.cwd, record.Cwd)
			}

			var msg struct {
				Role    string
				Content json.RawMessage
			}
			if json.Unmarshal(record.Message, &msg) != nil || source == "claude" && msg.Role != record.Type {
				return nil, fmt.Errorf("invalid session message at line %d", line)
			}

			if msg.Role != "user" && msg.Role != "assistant" {
				continue
			}

			role, content = msg.Role, msg.Content
		}

		text, err := conversationText(content)
		if err != nil {
			return nil, fmt.Errorf("invalid message at line %d", line)
		}

		text = strings.Map(terminal.Clean, text)
		if strings.TrimSpace(text) == "" {
			continue
		}

		if agent.PossibleSecret(text) {
			return nil, fmt.Errorf("possible secret at line %d; redact it before importing", line)
		}

		size += len(text)
		if size > 8<<20 || len(messages) >= 50000 {
			return nil, errors.New("conversation exceeds 8 MiB of text or 50000 messages")
		}

		messages = append(messages, agent.ImportedMessage{Role: role, Text: text})
	}

	if err := scan.Err(); err != nil {
		return nil, fmt.Errorf("read JSONL (16 MiB per line): %w", err)
	}

	return messages, ctx.Err()
}

func conversationText(raw json.RawMessage) (string, error) {
	var text string
	if len(raw) > 0 && raw[0] == '"' {
		err := json.Unmarshal(raw, &text)
		return text, err
	}

	var blocks []struct{ Type, Text string }
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", err
	}

	var parts []string

	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}

	return strings.Join(parts, "\n"), nil
}
