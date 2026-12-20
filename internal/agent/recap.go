// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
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
	start := len(s.Messages)
	for start > 0 {
		start--

		m := s.Messages[start]
		if m.Role == "user" && !m.LocalBash {
			break
		}
	}

	var r Recap
	for _, m := range s.Messages[start:] {
		r.observe(m)
	}

	return s.recapState(r, len(s.Messages))
}

// Recap scans only the selected chat up to its committed offset. It does not
// acquire the writer lock, recover interrupted turns or change latest.
func (summary Summary) Recap(ctx context.Context) (Recap, error) {
	saved := Session{dir: summary.dir}
	if err := saved.loadMeta(); err != nil {
		return Recap{}, err
	}

	var r Recap

	count := 0

	err := saved.scan(func(m message) bool { count++; r.observe(m); return ctx.Err() == nil })
	if err != nil {
		return Recap{}, err
	}

	if err := ctx.Err(); err != nil {
		return Recap{}, err
	}

	return saved.recapState(r, count), nil
}
