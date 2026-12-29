// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"bytes"
	"image"
	"strings"
	"testing"
)

func TestPasteboardImage(t *testing.T) {
	// Exercise the real AppKit bridge without reading or changing the user's clipboard.
	const fixture = `$.NSPasteboard.pasteboardWithUniqueName;
 try {
    const image = $.NSImage.alloc.initWithSize($.NSMakeSize(2, 2));
    image.lockFocus;
    $.NSColor.redColor.set;
    $.NSRectFill($.NSMakeRect(0,0,2,2));
    image.unlockFocus;
    const rep = $.NSBitmapImageRep.imageRepWithData(image.TIFFRepresentation);
    const encoded = rep.representationUsingTypeProperties(TYPE, $.NSDictionary.dictionary);
    p.setDataForType(encoded, 'public.FORMAT');`

	for _, format := range []string{"png", "jpeg", "tiff"} {
		t.Run(format, func(t *testing.T) {
			setup := strings.NewReplacer("TYPE", "$.NSBitmapImageFileType"+strings.ToUpper(format), "FORMAT", format).Replace(fixture)
			script := strings.Replace(pasteboardImage, "$.NSPasteboard.generalPasteboard;", setup, 1) + "\n} finally { p.releaseGlobally; }"

			data, err := clipboardBytes(t.Context(), []string{"osascript", "-l", "JavaScript", "-e", script})
			if err != nil {
				t.Fatal(err)
			}

			want := format
			if want == "tiff" {
				want = "png"
			}

			_, got, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil || got != want {
				t.Fatalf("got %q, want %q: %v", got, want, err)
			}
		})
	}
}
