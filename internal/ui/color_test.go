package ui

import (
	"strings"
	"testing"
)

// colorState forces ColorEnabled for the duration of a test and restores it.
func colorState(t *testing.T, enabled bool) {
	t.Helper()
	old := ColorEnabled
	t.Cleanup(func() { ColorEnabled = old })
	ColorEnabled = enabled
}

func TestColorCanBeDisabled(t *testing.T) {
	colorState(t, false)

	if got := Success("done"); got != "✔ done" {
		t.Fatalf("Success without color = %q, want plain output", got)
	}
	if got := Info("working"); got != "ℹ working" {
		t.Fatalf("Info without color = %q, want plain output", got)
	}
}

func TestMessageStylesWithoutColor(t *testing.T) {
	colorState(t, false)

	tests := map[string]struct {
		got  string
		want string
	}{
		"info":    {got: Info("msg"), want: "ℹ msg"},
		"success": {got: Success("msg"), want: "✔ msg"},
		"warning": {got: Warning("msg"), want: "⚠ msg"},
		"error":   {got: Error("msg"), want: "✖ msg"},
	}

	for name, tc := range tests {
		if tc.got != tc.want {
			t.Errorf("%s without color = %q, want %q", name, tc.got, tc.want)
		}
	}
}

func TestMessageStylesWrapColorCodes(t *testing.T) {
	colorState(t, true)

	tests := map[string]string{
		"info":    Info("msg"),
		"success": Success("msg"),
		"warning": Warning("msg"),
		"error":   Error("msg"),
	}

	for name, got := range tests {
		if !strings.HasSuffix(got, Reset) {
			t.Errorf("%s with color = %q, want a trailing reset sequence", name, got)
		}
		if !strings.Contains(got, "\033[") {
			t.Errorf("%s with color = %q, want ANSI escape codes", name, got)
		}
	}
}

func TestTextStylesAreIdentityWithoutColor(t *testing.T) {
	colorState(t, false)

	tests := map[string]func(string) string{
		"highlight": Highlight,
		"label":     Label,
		"muted":     Muted,
		"path":      Path,
		"accent":    Accent,
	}

	for name, style := range tests {
		if got := style("text"); got != "text" {
			t.Errorf("%s without color = %q, want plain text", name, got)
		}
	}
}

func TestTextStylesWrapTextWithColor(t *testing.T) {
	colorState(t, true)

	tests := map[string]struct {
		style  func(string) string
		prefix string
	}{
		"highlight": {style: Highlight, prefix: BrightCyan},
		"label":     {style: Label, prefix: Bold},
		"muted":     {style: Muted, prefix: Gray},
		"path":      {style: Path, prefix: Underline + Cyan},
		"accent":    {style: Accent, prefix: BrightMagenta},
	}

	for name, tc := range tests {
		got := tc.style("text")
		want := tc.prefix + "text" + Reset
		if got != want {
			t.Errorf("%s with color = %q, want %q", name, got, want)
		}
	}
}
