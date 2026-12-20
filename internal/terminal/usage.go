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

package terminal

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/update"
)

func UsageReport(total, last agent.Usage) string {
	var lines []string

	for _, part := range []struct {
		name string
		u    agent.Usage
	}{{"Last turn", last}, {"Session", total}} {
		u := part.u
		if u.Requests == 0 {
			continue
		}

		lines = append(lines, fmt.Sprintf("%s · %d responses", part.name, u.Requests))
		if !u.Complete {
			lines = append(lines, "Token usage incomplete")
			continue
		}

		lines = append(lines, fmt.Sprintf("Input %d · output %d · total %d", u.Input, u.Output, u.Input+u.Output))
		cache := "Cache — · without cache read —"

		if u.CacheKnown {
			hit := ""
			if u.Input > 0 {
				hit = fmt.Sprintf(" (%.1f%%)", 100*float64(u.Cached)/float64(u.Input))
			}

			cache = fmt.Sprintf("Cache read %d%s · fresh input %d · without cache read %d", u.Cached, hit, u.Input-u.Cached, u.Input-u.Cached+u.Output)
		}

		if u.CacheWrite > 0 {
			cache += fmt.Sprintf(" · cache write %d", u.CacheWrite)
		}

		cost := "—"
		if u.CostKnown {
			cost = fmt.Sprintf("$%.6f", u.Cost)
		}

		label := "Estimated API cost"
		if u.ReferenceCost {
			label = "Estimated API-equivalent cost (reference rates)"
		}

		lines = append(lines, cache, label+" "+cost)
		if u.Standard.Requests+u.Extended.Requests > 0 {
			lines = append(lines, "Standard · "+TierCell(u.Standard)+" · Extended · "+TierCell(u.Extended))
		}
	}

	if len(lines) == 0 {
		return "No usage reported yet"
	}

	return strings.Join(lines, "\n")
}

func StatusNumber(n int) string {
	text := strconv.Itoa(n)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}

	return text
}

func UsageCell(u agent.Usage, key string) string {
	if u.Requests == 0 {
		return "—"
	}

	if key == "Requests" {
		return StatusNumber(u.Requests)
	}

	if !u.Complete {
		return "—"
	}

	switch key {
	case "Input":
		return TokenCount(u.Input)
	case "Output":
		return TokenCount(u.Output)
	case "Total":
		return TokenCount(u.Input + u.Output)
	case "Est. cost":
		if u.CostKnown {
			return fmt.Sprintf("~$%.6f", u.Cost)
		}
	}

	if !u.CacheKnown {
		return "—"
	}

	switch key {
	case "  Uncached":
		return TokenCount(u.Input - u.Cached - u.CacheWrite)
	case "  Cache read":
		return TokenCount(u.Cached)
	case "  Cache write":
		return TokenCount(u.CacheWrite)
	case "Without reads":
		return TokenCount(u.Input - u.Cached + u.Output)
	}

	return "—"
}

func TierCount(t agent.TierUsage) string {
	if t.Requests == 0 {
		return "—"
	}

	return TokenCount(t.Input)
}

func TierCell(t agent.TierUsage) string {
	if t.Requests == 0 {
		return "—"
	}

	n := StatusNumber(t.Requests) + " req"
	if t.CostKnown {
		n += fmt.Sprintf(" · ~$%.4f", t.Cost)
	}

	return n
}

func TokenCount(n int) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}

	value := float64(n) / 1000
	for _, unit := range []string{"K", "M", "B", "T", "P", "E"} {
		if value < 999.95 {
			return strings.TrimSuffix(fmt.Sprintf("%.1f", value), ".0") + unit
		}

		value /= 1000
	}

	return fmt.Sprint(n)
}

func CompactionLabel(event agent.Compaction) string {
	if event.Summary {
		return fmt.Sprintf("Context summarized · ~%s → ~%s · /context summary", TokenCount(event.Before), TokenCount(event.After))
	}

	if event.Before == event.After {
		return "Reasoning archived · token savings unknown"
	}

	return fmt.Sprintf("Context archived · ~%s → ~%s · %d items archived", TokenCount(event.Before), TokenCount(event.After), event.Items)
}

func UpdateMessage(tag string) string {
	if !update.CanInstall() {
		return fmt.Sprintf("Toki %s available · update with your original install method", tag)
	}

	return fmt.Sprintf("Toki %s installed · restart tk", tag)
}
