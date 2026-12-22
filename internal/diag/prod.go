// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

//go:build !tokidebug

package diag

// Available is false in release builds. No writer is installed.
const Available = false
