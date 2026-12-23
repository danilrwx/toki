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

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Daily buckets share the atomic commit with Total and are not copied on fork.
// A missing date identifies a legacy balance, never a guessed activity day.
type DailyUsage struct {
	Day       string `json:"day,omitempty"`
	Model     string `json:"model,omitempty"`
	Usage     Usage  `json:"usage"`
	Refreshes int    `json:"refreshes,omitempty"`
}

func (a *Agent) track(u Usage, refresh bool) {
	a.trackModel(u, refresh, a.model.ID, a.provider.Provider)
}

func (a *Agent) trackModel(u Usage, refresh bool, model, providerName string) {
	s := a.session
	if len(s.Daily) == 0 && s.Total.Requests > 0 {
		s.Daily = append(s.Daily, DailyUsage{Usage: s.Total, Refreshes: s.Refreshes.Requests})
	}

	s.Total.add(u)

	day := a.clock().Format(time.DateOnly)

	if providerName != "" {
		model = providerName + "/" + model
	}

	for i := len(s.Daily) - 1; i >= 0; i-- {
		b := &s.Daily[i]
		if b.Day == day && b.Model == model {
			b.Usage.add(u)

			if refresh {
				b.Refreshes++
			}

			return
		}
	}

	b := DailyUsage{Day: day, Model: model, Usage: u}
	if refresh {
		b.Refreshes = 1
	}

	s.Daily = append(s.Daily, b)
}

type Activity struct {
	Total     Usage            `json:"total"`
	Sessions  int              `json:"sessions"`
	Projects  int              `json:"projects"`
	Days      map[string]Usage `json:"days"`
	Models    map[string]Usage `json:"models"`
	Refreshes int              `json:"refreshes"`
	Undated   int              `json:"undated_requests"`
	Skipped   int              `json:"skipped_sessions"`
}

type activitySession struct {
	Total     Usage        `json:"usage"`
	Refreshes Usage        `json:"cache_refresh"`
	Daily     []DailyUsage `json:"daily,omitempty"`
}

type ActivityLog struct {
	current  string
	projects map[string][]activitySession
	skipped  map[string]int
}

// Read counters only. No journal scans, locks, activation or model calls.
func (s *Session) ActivityLog(all bool) (ActivityLog, error) {
	log := ActivityLog{current: s.root, projects: make(map[string][]activitySession), skipped: make(map[string]int)}
	if s.root == "" {
		return log, nil
	}

	roots := []string{s.root}
	if all {
		parent := filepath.Dir(s.root)

		dirs, err := os.ReadDir(parent)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return log, err
		}

		roots = nil

		for _, dir := range dirs {
			if !dir.IsDir() || len(dir.Name()) != 64 {
				continue
			}

			if _, err := hex.DecodeString(dir.Name()); err == nil {
				roots = append(roots, filepath.Join(parent, dir.Name()))
			}
		}
	}

	for _, root := range roots {
		dirs, err := os.ReadDir(root)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return log, err
		}

		for _, dir := range dirs {
			if !dir.IsDir() || !validID(dir.Name()) {
				continue
			}

			path := filepath.Join(root, dir.Name(), "session.json")

			info, err := os.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}

			if err != nil || !info.Mode().IsRegular() {
				log.skipped[root]++
				continue
			}

			raw, err := os.ReadFile(path)

			var record activitySession
			if err != nil || json.Unmarshal(raw, &record) != nil {
				log.skipped[root]++
				continue
			}

			if len(record.Daily) == 0 && record.Total.Requests > 0 {
				record.Daily = []DailyUsage{{Usage: record.Total, Refreshes: record.Refreshes.Requests}}
			}

			// Child buckets belong to the parent chat, not additional sessions.
			children := filepath.Join(root, dir.Name(), "agents")

			entries, err := os.ReadDir(children)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				log.skipped[root]++
			}

			for _, e := range entries {
				if !e.IsDir() || !strings.HasPrefix(e.Name(), "a") {
					continue
				}

				child := Session{dir: filepath.Join(children, e.Name())}
				if child.loadMeta() != nil || child.Child == nil {
					log.skipped[root]++
					continue
				}

				record.Daily = append(record.Daily, child.Daily...)
			}

			log.projects[root] = append(log.projects[root], record)
		}
	}

	return log, nil
}

func (log ActivityLog) Summary(now time.Time, days int, all bool) Activity {
	a := Activity{Days: make(map[string]Usage), Models: make(map[string]Usage)}
	start, end := now.AddDate(0, 0, 1-days).Format(time.DateOnly), now.Format(time.DateOnly)

	for root, n := range log.skipped {
		if all || root == log.current {
			a.Skipped += n
		}
	}

	for root, chats := range log.projects {
		if !all && root != log.current {
			continue
		}

		before := a.Sessions
		for _, chat := range chats {
			requests := a.Total.Requests

			for _, bucket := range chat.Daily {
				if bucket.Day == "" {
					a.Undated += bucket.Usage.Requests
				}

				if days > 0 && (bucket.Day < start || bucket.Day > end) {
					continue
				}

				if bucket.Day != "" {
					u := a.Days[bucket.Day]
					u.add(bucket.Usage)
					a.Days[bucket.Day] = u
				}

				if bucket.Model != "" {
					u := a.Models[bucket.Model]
					u.add(bucket.Usage)
					a.Models[bucket.Model] = u
				}

				a.Total.add(bucket.Usage)
				a.Refreshes += bucket.Refreshes
			}

			if requests != a.Total.Requests {
				a.Sessions++
			}
		}

		if before != a.Sessions {
			a.Projects++
		}
	}

	return a
}
