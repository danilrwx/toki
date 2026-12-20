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
	"os"
	"testing"
)

func TestBrowserOpener(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("BROWSER", "")
	t.Setenv("CAPTURE", dir+"/args")

	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(dir+"/"+name, []byte("#!/bin/sh\n[ \"$#\" = 1 ] && printf '%s' \"$1\" > \"$CAPTURE\"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	const link = "https://fixture.invalid/authorize?redirect_uri=http%3A%2F%2F127.0.0.1%3A1234%2Fauth%2Fcallback&state=mock"
	openBrowser(t.Context(), link)

	data, err := os.ReadFile(dir + "/args")
	if err != nil || string(data) != link {
		t.Fatal("opener lost redirect_uri")
	}
}
