package logger

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/wkqco33/package_manager/internal/ui"
)

var (
	// DebugMode controls whether debug logs are printed.
	DebugMode bool
	// Quiet suppresses regular status output. Errors and warnings still go to stderr.
	Quiet bool

	// slogLogger is the internal structured logger backed by log/slog.
	slogLogger *slog.Logger
)

// stderrWriter resolves os.Stderr at write time so structured logs follow the
// current stderr instead of the file captured when the package was initialized.
type stderrWriter struct{}

func (stderrWriter) Write(p []byte) (int, error) { return os.Stderr.Write(p) }

func init() {
	opts := &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}
	// Use the standard text handler for console readability
	slogLogger = slog.New(slog.NewTextHandler(stderrWriter{}, opts))
}

// Info prints a regular user message.
func Info(format string, a ...any) {
	if Quiet {
		return
	}
	msg := fmt.Sprintf(format, a...)
	fmt.Fprintln(os.Stderr, ui.Info(msg))
}

// Success prints a success message.
func Success(format string, a ...any) {
	if Quiet {
		return
	}
	msg := fmt.Sprintf(format, a...)
	fmt.Fprintln(os.Stderr, ui.Success(msg))
}

// Error prints an error message.
func Error(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	fmt.Fprintln(os.Stderr, ui.Error(msg))
}

// Warn prints a warning message.
func Warn(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	fmt.Fprintln(os.Stderr, ui.Warning(msg))
}

// Debug logs a debug message via slog when DebugMode is true.
func Debug(msg string, args ...any) {
	if DebugMode {
		slogLogger.Debug(msg, args...)
	}
}
