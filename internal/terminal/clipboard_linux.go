// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

// Register the extra clipboard decoders only in Linux builds.
import (
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)
