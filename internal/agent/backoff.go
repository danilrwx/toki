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
	"net/http"
	"strconv"
	"time"
)

// Only retry an explicit rejection, never an ambiguous transport or stream failure.
func retryDelay(res *http.Response, attempt int, now time.Time) (time.Duration, bool) {
	if attempt >= 2 {
		return 0, false
	}

	switch res.StatusCode {
	case 429, 502, 503, 504:
	default:
		return 0, false
	}

	wait := time.Second << attempt

	if value := res.Header.Get("Retry-After"); value != "" {
		if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
			wait = max(wait, time.Duration(seconds)*time.Second)
		} else if date, err := http.ParseTime(value); err == nil {
			wait = max(wait, date.Sub(now))
		} else {
			return 0, false
		}
	}

	return wait, wait <= 30*time.Second
}
