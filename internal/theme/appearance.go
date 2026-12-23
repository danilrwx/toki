// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package theme

import (
	"fmt"
	"slices"
)

// Nil padding and empty strings inherit the original, background-aware layout.
type Block struct {
	X      *int   `yaml:"padding_x,omitempty" json:"padding_x,omitempty"`
	Y      *int   `yaml:"padding_y,omitempty" json:"padding_y,omitempty"`
	Marker string `yaml:"marker,omitempty" json:"marker,omitempty"`
	Rules  string `yaml:"rules,omitempty" json:"rules,omitempty"`
	Bold   string `yaml:"bold,omitempty" json:"bold,omitempty"`
	Fill   string `yaml:"fill,omitempty" json:"fill,omitempty"`
	Text   string `yaml:"text,omitempty" json:"text,omitempty"`
}

type Appearance struct {
	OriginalTools       bool   `yaml:"original_tools,omitempty" json:"original_tools,omitempty"`
	LegacyShellOnly     bool   `yaml:"shell_only,omitempty" json:"-"` // Accept configs saved by the embedded highlighting preview.
	ToolIndent          int    `yaml:"tool_indent,omitempty" json:"tool_indent,omitempty"`
	ToolWidth           int    `yaml:"tool_width,omitempty" json:"tool_width,omitempty"`
	ToolMarker          string `yaml:"tool_marker,omitempty" json:"tool_marker,omitempty"`
	Input               Block  `yaml:"input,omitempty" json:"input,omitzero"`
	User                Block  `yaml:"user,omitempty" json:"user,omitzero"`
	Reply               Block  `yaml:"reply,omitempty" json:"reply,omitzero"`
	Code                Block  `yaml:"code,omitempty" json:"code,omitzero"`
	ReplyBackground     bool   `yaml:"reply_background,omitempty" json:"reply_background,omitempty"`
	MaxLines            int    `yaml:"max_lines,omitempty" json:"max_lines,omitempty"`
	Emoji               bool   `yaml:"emoji,omitempty" json:"emoji,omitempty"`
	Monochrome          bool   `yaml:"monochrome,omitempty" json:"monochrome,omitempty"`
	DisableHyperlinks   bool   `yaml:"disable_hyperlinks,omitempty" json:"disable_hyperlinks,omitempty"`
	PlainLinks          bool   `yaml:"plain_links,omitempty" json:"plain_links,omitempty"`
	ShowLinkURL         bool   `yaml:"show_link_url,omitempty" json:"show_link_url,omitempty"`
	HideCopy            bool   `yaml:"hide_copy,omitempty" json:"hide_copy,omitempty"`
	HideLanguage        bool   `yaml:"hide_language,omitempty" json:"hide_language,omitempty"`
	PlainTools          bool   `yaml:"plain_tools,omitempty" json:"plain_tools,omitempty"`
	DetailedTools       bool   `yaml:"detailed_tools,omitempty" json:"detailed_tools,omitempty"`
	PlainCode           bool   `yaml:"plain_code,omitempty" json:"plain_code,omitempty"`
	HideStats           bool   `yaml:"hide_stats,omitempty" json:"hide_stats,omitempty"`
	HideDuration        bool   `yaml:"hide_duration,omitempty" json:"hide_duration,omitempty"`
	HideInput           bool   `yaml:"hide_input_tokens,omitempty" json:"hide_input_tokens,omitempty"`
	HideOutput          bool   `yaml:"hide_output_tokens,omitempty" json:"hide_output_tokens,omitempty"`
	HideFresh           bool   `yaml:"hide_fresh_tokens,omitempty" json:"hide_fresh_tokens,omitempty"`
	CacheHit            bool   `yaml:"cache_hit,omitempty" json:"cache_hit,omitempty"`
	HideCost            bool   `yaml:"hide_cost,omitempty" json:"hide_cost,omitempty"`
	HideCacheAlerts     bool   `yaml:"hide_cache_alerts,omitempty" json:"hide_cache_alerts,omitempty"`
	HideRefresh         bool   `yaml:"hide_refresh,omitempty" json:"hide_refresh,omitempty"`
	HideResume          bool   `yaml:"hide_resume,omitempty" json:"hide_resume,omitempty"`
	HideDraft           bool   `yaml:"hide_draft_notice,omitempty" json:"hide_draft_notice,omitempty"`
	ToolMargin          *int   `yaml:"tool_margin,omitempty" json:"tool_margin,omitempty"`
	ToolColumn          int    `yaml:"tool_column,omitempty" json:"tool_column,omitempty"`
	ToolDivider         string `yaml:"tool_divider,omitempty" json:"tool_divider,omitempty"`
	ToolTimeFirst       bool   `yaml:"tool_time_first,omitempty" json:"tool_time_first,omitempty"`
	HideSingleToolCount bool   `yaml:"hide_single_tool_count,omitempty" json:"hide_single_tool_count,omitempty"`
	ToolTotals          bool   `yaml:"tool_totals,omitempty" json:"tool_totals,omitempty"`
	HideToolTime        bool   `yaml:"hide_tool_time,omitempty" json:"hide_tool_time,omitempty"`
	HideLiveTokens      bool   `yaml:"hide_live_tokens,omitempty" json:"hide_live_tokens,omitempty"`
	HidePhrases         bool   `yaml:"hide_phrases,omitempty" json:"hide_phrases,omitempty"`
	Static              bool   `yaml:"static,omitempty" json:"static,omitempty"`
	HideStatus          bool   `yaml:"hide_status,omitempty" json:"hide_status,omitempty"`
}

var (
	ToolDividers = []string{"", "left", "none"}
	Markers      = []string{"", "none", "┃", "▎", "›", "❯", ">", "●", "✦", "💬", "✍️", "🤖", "🧑", "📝", "💻"}
	Rules        = []string{"", "top", "bottom", "both"}
	Weights      = []string{"", "normal", "first", "all"}
	Colors       = []string{"", "base00", "base01", "base02", "base03", "base04", "base05", "base06", "base07", "base08", "base09", "base0A", "base0B", "base0C", "base0D", "base0E", "base0F"}
)

func ValidColor(value string) bool {
	return slices.Contains(Colors, value) || colorPattern.MatchString(value)
}

func (a Appearance) Validate() error {
	if !slices.Contains([]int{0, 2, 4, 8}, a.ToolIndent) || !slices.Contains([]int{0, 80, 100, 120, 160}, a.ToolWidth) || !slices.Contains(Markers, a.ToolMarker) {
		return fmt.Errorf("ui.appearance: invalid tool_indent, tool_width or tool_marker")
	}

	if a.ToolMargin != nil && (*a.ToolMargin < 0 || *a.ToolMargin > 8) || !slices.Contains([]int{0, 1, 4, 6, 8, 10, 12}, a.ToolColumn) || !slices.Contains(ToolDividers, a.ToolDivider) {
		return fmt.Errorf("ui.appearance: invalid tool_margin, tool_column or tool_divider")
	}

	if a.MaxLines < 0 || a.MaxLines > 12 {
		return fmt.Errorf("ui.appearance.max_lines must be 0–12")
	}

	for _, b := range []Block{a.Input, a.User, a.Reply, a.Code} {
		if b.X != nil && (*b.X < 0 || *b.X > 8) || b.Y != nil && (*b.Y < 0 || *b.Y > 3) {
			return fmt.Errorf("ui.appearance: padding_x must be 0–8 and padding_y 0–3")
		}

		if !slices.Contains(Markers, b.Marker) || !slices.Contains(Rules, b.Rules) || !slices.Contains(Weights, b.Bold) || !ValidColor(b.Fill) || !ValidColor(b.Text) {
			return fmt.Errorf("ui.appearance: invalid marker, rules, bold or color")
		}
	}

	return nil
}
