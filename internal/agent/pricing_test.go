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
	"math"
	"testing"
)

func TestPriceTierAndCache(t *testing.T) {
	p := &Prices{Input: 2, Cached: new(0.1), Output: 10, Above: 272000, Reference: true, Long: &Prices{Input: 4, Cached: new(0.2), Output: 15, Reference: true}}
	for _, tc := range []struct {
		input, cached, out int
		cost               float64
	}{{272000, 270000, 325, .03425}, {586900, 586771, 325, .1227452}} {
		u := measure(completion{promptTokens: tc.input, completionTokens: tc.out, cached: &tc.cached, measured: true}, p)
		if !u.CostKnown || !u.ReferenceCost || math.Abs(u.Cost-tc.cost) > 1e-10 {
			t.Fatal(tc, u)
		}
	}

	if u := measure(completion{promptTokens: 100, completionTokens: 1, measured: true}, p); u.CostKnown {
		t.Fatal("guessed cache usage")
	}

	p.Long.Cached = nil
	if u := measure(completion{promptTokens: 400000, completionTokens: 10, cached: new(300000), measured: true}, p); u.CostKnown {
		t.Fatal("guessed missing cached price")
	}
}
