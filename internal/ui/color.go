package ui

import "fmt"

// ColorEnabled controls whether ANSI styled output is used.
// It is enabled by default for compatibility and updated to match terminal state during CLI initialization.
var ColorEnabled = true

// ANSI style constants (combinations for a modern CLI design)
const (
	Reset     = "\033[0m"
	Bold      = "\033[1m"
	Dim       = "\033[2m"
	Underline = "\033[4m"

	// Basic colors
	Red     = "\033[31m"
	Green   = "\033[32m"
	Yellow  = "\033[33m"
	Blue    = "\033[34m"
	Magenta = "\033[35m"
	Cyan    = "\033[36m"
	White   = "\033[37m"
	Gray    = "\033[90m"

	// Bright colors (more noticeable)
	BrightRed     = "\033[91m"
	BrightGreen   = "\033[92m"
	BrightYellow  = "\033[93m"
	BrightBlue    = "\033[94m"
	BrightMagenta = "\033[95m"
	BrightCyan    = "\033[96m"
)

// Info message style
func Info(msg string) string {
	if !ColorEnabled {
		return fmt.Sprintf("ℹ %s", msg)
	}
	return fmt.Sprintf("%s%s %s%s", BrightBlue, "ℹ", msg, Reset)
}

// Success message style
func Success(msg string) string {
	if !ColorEnabled {
		return fmt.Sprintf("✔ %s", msg)
	}
	return fmt.Sprintf("%s%s%s %s%s", Bold, BrightGreen, "✔", msg, Reset)
}

// Warning message style
func Warning(msg string) string {
	if !ColorEnabled {
		return fmt.Sprintf("⚠ %s", msg)
	}
	return fmt.Sprintf("%s%s%s %s%s", Bold, BrightYellow, "⚠", msg, Reset)
}

// Error message style
func Error(msg string) string {
	if !ColorEnabled {
		return fmt.Sprintf("✖ %s", msg)
	}
	return fmt.Sprintf("%s%s%s %s%s", Bold, BrightRed, "✖", msg, Reset)
}

// Highlight text style
func Highlight(msg string) string {
	if !ColorEnabled {
		return msg
	}
	return fmt.Sprintf("%s%s%s", BrightCyan, msg, Reset)
}

// Label text style
func Label(msg string) string {
	if !ColorEnabled {
		return msg
	}
	return fmt.Sprintf("%s%s%s", Bold, msg, Reset)
}

// Muted text style
func Muted(msg string) string {
	if !ColorEnabled {
		return msg
	}
	return fmt.Sprintf("%s%s%s", Gray, msg, Reset)
}

// Path text style
func Path(msg string) string {
	if !ColorEnabled {
		return msg
	}
	return fmt.Sprintf("%s%s%s%s", Underline, Cyan, msg, Reset)
}

// Accent text style
func Accent(msg string) string {
	if !ColorEnabled {
		return msg
	}
	return fmt.Sprintf("%s%s%s", BrightMagenta, msg, Reset)
}
