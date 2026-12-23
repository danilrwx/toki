package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Recap is a local view of the last exchange, not a model summary. Never
// include system instructions, tool output, image data or unfinished text.
type Recap struct {
	At                     time.Time
	Prompt, Answer         string
	Images, Tools          int
	Calls                  []string
	Reply                  *ReplyStats
	Failed, Running, Draft bool
}

func (r *Recap) observe(m message) {
	switch {
	case m.Role == "user" && !m.LocalBash:
		*r = Recap{Prompt: m.Content, Images: len(m.Images), At: m.At}
	case m.Role == "assistant" && len(m.Calls) > 0:
		for _, call := range m.Calls {
			label := call.Function.Name
			if label == "bash" {
				if cmd, err := parseBash(call.Function.Arguments); err == nil {
					label = cmd
				}
			}

			r.Tools++
			if len(r.Calls) == 3 {
				r.Calls = r.Calls[1:]
			}

			r.Calls = append(r.Calls, label)
		}
	case m.Role == "assistant" && m.Content != interruptedReply:
		r.Answer = m.Content

		r.At = m.At
		if m.Reply != nil {
			stats := *m.Reply
			r.Reply = &stats
		}
	}
}

func (s *Session) recapState(r Recap, count int) Recap {
	r.Running = s.Running

	r.Draft = s.DraftOnly
	if n := len(s.Failures); n > 0 {
		r.Failed = s.Failures[n-1].After >= count
	}

	return r
}

// LastRecap is only for the idle owner of an open chat.
func (s *Session) LastRecap() Recap {
	start := lastPromptIndex(s.Messages)

	var r Recap
	for _, m := range s.Messages[start:] {
		r.observe(m)
	}

	return s.recapState(r, len(s.Messages))
}

func lastPromptIndex(messages []message) int {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" && !messages[i].LocalBash {
			return i
		}
	}

	return 0
}

// Recap reads only the final exchange. It does not acquire the writer lock,
// recover interrupted turns or change latest.
func (summary Summary) Recap(ctx context.Context) (Recap, error) {
	saved := Session{dir: summary.dir}
	if err := saved.loadMeta(); err != nil {
		return Recap{}, err
	}

	var r Recap

	if saved.Offset == 0 {
		start := lastPromptIndex(saved.Messages)
		for _, m := range saved.Messages[start:] {
			r.observe(m)
		}

		return saved.recapState(r, len(saved.Messages)), nil
	}

	messages, count, err := saved.journalRecap(ctx)
	if err != nil {
		return Recap{}, err
	}

	for _, m := range messages {
		r.observe(m)
	}

	return saved.recapState(r, count), nil
}

// journalRecap reads backward until the last user prompt and decodes only
// that exchange. Old chats can hold large journals and previews must stay fast.
func (s *Session) journalRecap(ctx context.Context) ([]message, int, error) {
	f, err := os.Open(filepath.Join(s.dir, "messages.jsonl"))
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()

	var (
		raw   [][]byte
		found bool
	)

	err = readBackwards(f, s.Offset, ctx, func(line []byte) (bool, error) {
		var head struct {
			Role      string `json:"role"`
			LocalBash bool   `json:"local_bash"`
		}
		if json.Unmarshal(line, &head) != nil {
			return false, errors.New("invalid journal message")
		}

		raw = append(raw, bytes.Clone(line))

		if head.Role == "user" && !head.LocalBash {
			found = true
			return true, nil
		}

		return false, nil
	})
	if err != nil {
		return nil, 0, err
	}

	count := len(raw)
	if !found && len(raw) == 0 {
		return nil, 0, nil
	}

	slices.Reverse(raw)

	messages := make([]message, 0, len(raw))
	for _, line := range raw {
		var m message
		if err := json.Unmarshal(line, &m); err != nil {
			return nil, 0, err
		}

		messages = append(messages, m)
	}

	if len(s.Failures) > 0 {
		count, err = countLines(f, s.Offset, ctx)
		if err != nil {
			return nil, 0, err
		}
	}

	return messages, count, nil
}

// readBackwards visits complete JSONL lines from end to start. Stop early when
// visit returns true. A line may span blocks; the tail fragment is carried.
func readBackwards(r io.ReaderAt, end int64, ctx context.Context, visit func([]byte) (bool, error)) error {
	const blockSize = 64 << 10

	buf := make([]byte, blockSize)

	var carry []byte

	pos := end
	for pos > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}

		size := min(int64(len(buf)), pos)
		pos -= size

		if _, err := r.ReadAt(buf[:size], pos); err != nil {
			return err
		}

		data := make([]byte, 0, int(size)+len(carry))
		data = append(data, buf[:size]...)
		data = append(data, carry...)
		carry = nil

		lines := bytes.Split(data, []byte("\n"))
		for i := len(lines) - 1; i >= 0; i-- {
			line := lines[i]
			if i == 0 && pos > 0 {
				carry = bytes.Clone(line)

				break
			}

			if len(line) == 0 {
				continue
			}

			stop, err := visit(line)
			if err != nil || stop {
				return err
			}
		}
	}

	return nil
}

func countLines(r io.ReaderAt, end int64, ctx context.Context) (int, error) {
	buf := make([]byte, 64<<10)
	count := 0

	pos := int64(0)
	for pos < end {
		if err := ctx.Err(); err != nil {
			return 0, err
		}

		size := min(int64(len(buf)), end-pos)
		if _, err := r.ReadAt(buf[:size], pos); err != nil {
			return 0, err
		}

		count += bytes.Count(buf[:size], []byte("\n"))

		pos += size
	}

	return count, nil
}
