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

package codex

import (
	"strings"
	"testing"
)

func TestCodexLegacyAndError(t *testing.T) {
	var in strings.Builder

	q, err := readLimits(strings.NewReader("{\"id\":1}\n"+`{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":14,"windowDurationMins":10080}}}}`), &in)
	if err != nil || q.Weekly.Remaining != 86 || !q.FiveHour.Seen.IsZero() {
		t.Fatal(err, q)
	}

	_, err = readLimits(strings.NewReader(`{"id":1,"error":{"message":"private-fixture"}}`), &in)
	if err == nil || strings.Contains(err.Error(), "private-fixture") {
		t.Fatal("unsafe failure")
	}
}
