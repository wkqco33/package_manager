package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/wkqco33/package_manager/internal/apperr"
)

// captureStderr runs fn while capturing everything the logger writes to stderr.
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

func TestExitCodeDistinguishesInvalidInput(t *testing.T) {
	tests := map[string]struct {
		err  error
		want int
	}{
		"nil error":             {err: nil, want: 0},
		"invalid input":         {err: apperr.New(apperr.CodeInvalidInput, "bad flag"), want: 2},
		"wrapped invalid input": {err: fmt.Errorf("execute ppm command: %w", apperr.New(apperr.CodeInvalidInput, "unknown command")), want: 2},
		"config error":          {err: apperr.New(apperr.CodeConfig, "missing config"), want: 1},
		"plain error":           {err: errors.New("boom"), want: 1},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := ExitCode(tc.err); got != tc.want {
				t.Fatalf("ExitCode() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestPrintErrorSurfacesStructuredCode(t *testing.T) {
	output := captureStderr(t, func() {
		PrintError(apperr.Wrap(apperr.CodeNetwork, errors.New("dial tcp: refused"), "download failed"))
	})

	if !strings.Contains(output, "NETWORK_ERROR") {
		t.Fatalf("stderr = %q, want the AppError code", output)
	}
	if !strings.Contains(output, "download failed") {
		t.Fatalf("stderr = %q, want the AppError message", output)
	}
	if !strings.Contains(output, "dial tcp: refused") {
		t.Fatalf("stderr = %q, want the wrapped cause", output)
	}
}

func TestPrintErrorIgnoresNil(t *testing.T) {
	if output := captureStderr(t, func() { PrintError(nil) }); output != "" {
		t.Fatalf("stderr = %q, want no output for nil error", output)
	}
}

func TestRunReportsUnknownCommandAsInvalidInput(t *testing.T) {
	var code int
	output := captureStderr(t, func() {
		code = Run([]string{"definitely-not-a-command"})
	})

	if code != 2 {
		t.Fatalf("Run() = %d, want 2 for an unknown command", code)
	}
	if !strings.Contains(output, "INVALID_INPUT") || !strings.Contains(output, "definitely-not-a-command") {
		t.Fatalf("stderr = %q, want the invalid input code and the offending command", output)
	}
}
