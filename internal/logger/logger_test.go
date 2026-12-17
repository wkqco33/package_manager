package logger

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/wkqco33/package_manager/internal/ui"
)

// captureStderr runs fn while capturing everything written to os.Stderr.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	original := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = writer
	t.Cleanup(func() { os.Stderr = original })
	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(reader)
		done <- string(data)
	}()
	defer writer.Close()
	fn()
	writer.Close()
	os.Stderr = original
	output := <-done
	reader.Close()
	return output
}

// isolateState disables color output and restores the package flags after the test.
func isolateState(t *testing.T, debug, quiet bool) {
	t.Helper()
	oldDebug, oldQuiet := DebugMode, Quiet
	oldColor := ui.ColorEnabled
	t.Cleanup(func() {
		DebugMode, Quiet = oldDebug, oldQuiet
		ui.ColorEnabled = oldColor
	})
	ui.ColorEnabled = false
	DebugMode, Quiet = debug, quiet
}

func TestInfoAndSuccessWriteToStderr(t *testing.T) {
	isolateState(t, false, false)

	output := captureStderr(t, func() {
		Info("installing %s", "ppm")
		Success("installed %s", "ppm")
	})

	if !strings.Contains(output, "installing ppm") {
		t.Fatalf("stderr = %q, want the info message", output)
	}
	if !strings.Contains(output, "installed ppm") {
		t.Fatalf("stderr = %q, want the success message", output)
	}
}

func TestQuietSuppressesInfoButKeepsErrorsAndWarnings(t *testing.T) {
	isolateState(t, false, true)

	output := captureStderr(t, func() {
		Info("hidden info")
		Success("hidden success")
		Warn("visible warning")
		Error("visible error")
	})

	if strings.Contains(output, "hidden") {
		t.Fatalf("stderr = %q, want info and success suppressed", output)
	}
	if !strings.Contains(output, "visible warning") {
		t.Fatalf("stderr = %q, want the warning", output)
	}
	if !strings.Contains(output, "visible error") {
		t.Fatalf("stderr = %q, want the error", output)
	}
}

func TestDebugRequiresDebugMode(t *testing.T) {
	isolateState(t, false, false)
	if output := captureStderr(t, func() { Debug("hidden detail", "key", "value") }); output != "" {
		t.Fatalf("stderr = %q, want no debug output without DebugMode", output)
	}

	DebugMode = true
	output := captureStderr(t, func() { Debug("visible detail", "key", "value") })
	if !strings.Contains(output, "visible detail") {
		t.Fatalf("stderr = %q, want the debug message", output)
	}
	if !strings.Contains(output, "key=value") {
		t.Fatalf("stderr = %q, want structured attributes", output)
	}
}

func TestMessagesUseUIMarkersWithoutColor(t *testing.T) {
	isolateState(t, false, false)

	output := captureStderr(t, func() {
		Info("i")
		Success("s")
		Warn("w")
		Error("e")
	})

	for _, marker := range []string{"ℹ", "✔", "⚠", "✖"} {
		if !strings.Contains(output, marker) {
			t.Errorf("stderr = %q, want marker %q", output, marker)
		}
	}
	if strings.Contains(output, "\033[") {
		t.Fatalf("stderr = %q, want no ANSI escapes when color is disabled", output)
	}
}
