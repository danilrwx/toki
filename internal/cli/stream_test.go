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

package cli

import (
	"context"
	"strings"
	"testing"
)

func TestStreamPreviewIsTransient(t *testing.T) {
	c := testChat(t)
	_ = c.send("start")
	n := len(c.thread)
	c.stream.append("hello **preview")
	c.Update(tick{})

	if !strings.Contains(c.content, "preview") || len(c.thread) != n || c.lastAnswer != "" {
		t.Fatal(c.content)
	}

	c.stream.append("**\n\n" + strings.Repeat("row\n\n", 50))
	c.Update(tick{})
	c.view.SetYOffset(1)
	c.stream.append("tail")
	c.Update(tick{})

	if c.view.YOffset != 1 || !strings.Contains(c.content, "tail") {
		t.Fatal("lost scroll position or delta")
	}

	c.Update(result{err: context.Canceled})

	if strings.Contains(c.content, "preview") || c.lastAnswer != "" || c.stream != nil {
		t.Fatal(c.content)
	}
}
