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

import "sync"

// Input keeps attachments with the user message they describe.
type Input struct {
	Text   string
	Images []string
}

// Steering hands a batch to either the agent or the editor, never both.
type Steering struct {
	mu      sync.Mutex
	pending []Input
}

func (q *Steering) Push(text string, images ...string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.pending) >= 16 {
		return false
	}

	q.pending = append(q.pending, Input{Text: text, Images: images})

	return true
}

func (q *Steering) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()

	return len(q.pending)
}

func (q *Steering) Take() []Input {
	if q == nil {
		return nil
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	items := q.pending
	q.pending = nil

	return items
}

// Next starts a follow-up when steering arrived after the final response.
// Leave remaining messages for the agent to consume individually.
func (q *Steering) Next() (Input, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.pending) == 0 {
		return Input{}, false
	}

	first := q.pending[0]
	q.pending[0] = Input{}
	q.pending = q.pending[1:]

	return first, true
}
