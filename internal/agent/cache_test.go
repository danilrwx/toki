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

import "testing"

func TestCacheDrops(t *testing.T) {
	a := &Agent{session: &Session{}}
	observe := func(input, read int) {
		m := completion{promptTokens: input}
		if read >= 0 {
			m.cached = &read
		}

		a.record(m)
	}
	observe(4000, 0)
	observe(4000, 3600)
	observe(4000, 2000)
	observe(4000, 600)
	observe(4000, 0)
	observe(4000, 0)
	observe(4000, 3800)
	observe(3999, 0)
	observe(4000, 3800)
	observe(4000, -1)
	observe(4000, 0)

	if events := a.CacheAlerts(); len(events) != 2 || events[0].After.Read != 600 || events[1].After.Read != 0 || a.usage.Misses != 1 || a.usage.Drops != 1 || a.session.Total != a.usage || len(a.CacheAlerts()) != 0 {
		t.Fatal(events, a.usage)
	}

	a.resetUsage()
	observe(5000, 4900)
	observe(5000, 0)

	if a.usage.Misses != 1 || a.usage.Drops != 0 || a.session.Total.Misses != 2 || a.session.Total.Drops != 1 {
		t.Fatal(a.usage, a.session.Total)
	}
}
