// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"fmt"

	"github.com/danilrwx/toki/internal/diag"
)

func (a *Agent) childBatch(ctx context.Context, batch []invocation) error {
	s, p := a.session, a.Children()
	for _, tool := range batch {
		s.ActiveGroup = append(s.ActiveGroup, tool.ID)
	}

	if err := a.diagCheckpoint(diag.BeforeTool, batch[0].ID); err != nil {
		s.ActiveGroup = nil

		return err
	}

	jobs := make([]*childJob, len(batch))
	for i, tool := range batch {
		if ctx.Err() != nil {
			break
		}

		j, err := a.launchChild(tool.child)
		if err != nil {
			continue
		}

		jobs[i] = j
		if a.emit != nil {
			a.emit(ToolEvent{Name: "agent", ChildID: p.snapshot(j).ID, Command: tool.child.Task, Arguments: tool.Function.Arguments})
		}
	}

	for i, j := range jobs {
		tool := batch[i]
		done := ToolFinished{Name: "agent"}
		text := "Could not start agent."

		if j == nil {
			s.Messages = append(s.Messages, message{Role: "tool", CallID: tool.ID, Content: text})
			continue
		}

		if !tool.child.Background {
			select {
			case <-j.done:
			case <-j.detached:
			case <-ctx.Done():
				p.mu.Lock()
				for _, other := range jobs {
					if other != nil && !other.info.Background && other.cancel != nil {
						other.cancel()
					}
				}
				p.mu.Unlock()

				select {
				case <-j.done:
				case <-j.detached:
				}
			}
		}

		info := p.snapshot(j)
		done.ChildID = info.ID
		done.Task = info.Task

		done.Elapsed = a.clock().Sub(info.Started)
		if !info.Ended.IsZero() {
			done.Elapsed = info.Ended.Sub(info.Started)
		}

		done.Success = !info.Failed
		done.Model = info.Model
		done.Complexity = info.Complexity
		done.ChildUsage = info.Usage

		text = info.Result
		if info.Background {
			done.Background = true
			text = fmt.Sprintf("Agent a%d started in background. Result will arrive automatically.", info.ID)
			done.Success = true
		}

		if a.toolFinished != nil {
			a.toolFinished(done)
		}

		s.Messages = append(s.Messages, message{Role: "tool", CallID: tool.ID, Content: text, Finished: &done})
	}

	s.ActiveGroup = nil

	if err := a.diagCheckpoint(diag.AfterTool, ""); err != nil {
		return err
	}

	return ctx.Err()
}
