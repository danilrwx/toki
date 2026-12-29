// Copyright 2026 Daniil Antoshin
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package agent

// ContextStats measures projected history, not tokenizer output. Image URLs
// and encrypted reasoning are opaque; their byte sizes are not token costs.
type ContextSizeEntry struct {
	Role         string
	Index, Bytes int
}

type ContextStats struct {
	ImageTokens int
	Largest     [5]ContextSizeEntry
	// Compare the same set of measured results. Older journal entries and
	// synthetic tool replies have no recorded pre-filter size.
	MeasuredResults, OriginalBytes, ProjectedBytes, FilteredResults, Compactions int
	ArchivedTools, ArchivedImages, ArchivedReplies, Stale                        int
	Budget                                                                       int
	Paused                                                                       bool
	User, Assistant, Instructions, Tools, Calls, Reasoning, Images               int
	Summarized                                                                   int
	FileDiffs, DiffBytes                                                         int
	Prompts, Results, Attachments, Repeats, SavedBytes                           int
	// A hint is only useful when the model stops repeating itself. RepeatMisses
	// counts exact-repeat hints that another run of the same command followed.
	RepeatMisses int
	// Corrections are argument rejections answered in this agent's lifetime.
	Corrections, CorrectionHits int
}

// ContextStats is only requested by the idle UI. Never expose message text.
func (a *Agent) ContextStats() ContextStats {
	stats := ContextStats{Compactions: a.session.Compactions, Budget: int(a.contextPolicy.Budget), Paused: a.session.ContextPaused}

	archived := make(map[int]bool)
	for _, e := range a.session.Archived {
		archived[e.Index] = true

		m := a.session.Messages[e.Index]
		if e.Index >= a.session.summaryEnd() {
			stats.ArchivedImages += len(m.Images)
		}

		switch m.Role {
		case "assistant":
			stats.ArchivedReplies++
		case "tool":
			if len(m.Images) == 0 && m.ImageRef == 0 {
				stats.ArchivedTools++
			}
		}

		if e.Stale {
			stats.Stale++
		}
	}

	for _, m := range a.session.Messages[:a.session.summaryEnd()] {
		stats.ArchivedImages += len(m.Images)
	}

	history := a.context("")
	shift := len(a.session.Messages) - len(history)
	stats.Summarized = max(0, a.session.summaryEnd()-1)
	stats.Corrections, stats.CorrectionHits = a.corrections, a.correctionHits

	var repeated []int

	for i, m := range history {
		for j, e := range stats.Largest {
			if len(m.Content) > e.Bytes {
				copy(stats.Largest[j+1:], stats.Largest[j:])
				stats.Largest[j] = ContextSizeEntry{Role: m.Role, Index: i + 1, Bytes: len(m.Content)}

				break
			}
		}

		stats.Attachments += len(m.Images)

		stats.ImageTokens += imageTokenEstimate * len(m.Images)
		for _, url := range m.Images {
			stats.Images += len(url)
		}

		switch m.Role {
		case "system":
			stats.Instructions += len(m.Content)
		case "user":
			stats.Prompts++
			stats.User += len(m.Content)
		case "tool":
			i += shift
			stats.Results++

			stats.Tools += len(m.Content)
			if raw := m.OriginalBytes; raw != nil && *raw >= 0 {
				stats.MeasuredResults++
				stats.OriginalBytes += *raw

				stats.ProjectedBytes += len(m.Content)
				if *raw > len(a.session.Messages[i].Content) {
					stats.FilteredResults++
				}
			}

			if m.Content == identicalRepeat && !archived[i] {
				repeated = append(repeated, i)
			}

			if saved := len(a.session.Messages[i].Content) - len(m.Content); saved > 0 && !archived[i] {
				if m.fileDiff {
					stats.FileDiffs++
					stats.DiffBytes += saved
				} else {
					stats.Repeats++
					stats.SavedBytes += saved
				}
			}
		case "assistant":
			stats.Assistant += len(m.Content)
			for _, call := range m.Calls {
				stats.Calls += len(call.Function.Arguments)
			}

			if a.provider.Responses {
				for _, raw := range m.Items {
					if reasoningItem(raw) {
						stats.Reasoning += len(raw)
					}
				}
			}
		}
	}

	for _, i := range repeated {
		hint := a.session.Messages[i]

		for _, next := range a.session.Messages[i+1:] {
			if next.Role != "tool" || next.Command != hint.Command {
				continue
			}

			if next.Content == hint.Content {
				stats.RepeatMisses++
			}

			break
		}
	}

	for _, skill := range a.pendingSkills {
		stats.Instructions += len(skill)
	}

	return stats
}
