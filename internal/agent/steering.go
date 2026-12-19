package agent

import "sync"

// Steering hands a batch to either the agent or the editor, never both.
type Steering struct {
	mu      sync.Mutex
	pending []string
}

func (q *Steering) Push(text string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.pending) >= 16 {
		return false
	}

	q.pending = append(q.pending, text)

	return true
}

func (q *Steering) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()

	return len(q.pending)
}

func (q *Steering) Take() []string {
	if q == nil {
		return nil
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	items := q.pending
	q.pending = nil

	return items
}
