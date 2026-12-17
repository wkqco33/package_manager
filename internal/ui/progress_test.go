package ui

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// animationState forces animation and color for the test and restores them.
func animationState(t *testing.T, enabled bool) {
	t.Helper()
	oldAnimation, oldColor := AnimationEnabled, ColorEnabled
	t.Cleanup(func() {
		AnimationEnabled, ColorEnabled = oldAnimation, oldColor
	})
	AnimationEnabled = enabled
	ColorEnabled = false
}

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

func TestProgressBarWritesNothingWhenAnimationDisabled(t *testing.T) {
	animationState(t, false)

	bar := NewProgressBar(10, 10, "Downloading")
	output := captureStderr(t, func() {
		bar.Update(5)
		bar.Increment()
		bar.Render()
		bar.Finish()
	})

	if output != "" {
		t.Fatalf("stderr = %q, want no output when animation is disabled", output)
	}
	if bar.Current != 6 {
		t.Fatalf("Current = %d, want 6", bar.Current)
	}
}

func TestProgressBarFinishCompletesAndTerminatesLine(t *testing.T) {
	animationState(t, true)

	bar := NewProgressBar(10, 10, "Downloading")
	output := captureStderr(t, func() {
		bar.Update(3)
		bar.Finish()
	})

	if bar.Current != 10 {
		t.Fatalf("Current = %d, want the total after Finish", bar.Current)
	}
	if !strings.Contains(output, "100%") {
		t.Fatalf("stderr = %q, want a 100%% marker", output)
	}
	if !strings.Contains(output, "(10/10)") {
		t.Fatalf("stderr = %q, want the completed counter", output)
	}
	if !strings.HasSuffix(output, "\n") {
		t.Fatalf("stderr = %q, want a trailing newline", output)
	}
}

func TestProgressBarClampsCurrentToTotal(t *testing.T) {
	animationState(t, true)

	bar := NewProgressBar(10, 10, "Downloading")
	captureStderr(t, func() { bar.Update(999) })

	if bar.Current != 10 {
		t.Fatalf("Current = %d, want the total as the upper bound", bar.Current)
	}
}

func TestProgressBarReportsBytesWhenTotalIsUnknown(t *testing.T) {
	animationState(t, true)

	bar := NewProgressBar(0, 10, "Extracting")
	output := captureStderr(t, func() { bar.Update(2048) })

	if !strings.Contains(output, "2048 bytes") {
		t.Fatalf("stderr = %q, want the byte counter for unknown totals", output)
	}
}

func TestProgressReaderForwardsDataAndUpdatesBar(t *testing.T) {
	animationState(t, false)

	bar := NewProgressBar(11, 10, "Downloading")
	reader := &ProgressReader{Reader: io.NopCloser(strings.NewReader("hello world")), Bar: bar}

	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("ReadAll failed: %v", err)
	}
	if string(data) != "hello world" {
		t.Fatalf("data = %q, want the source payload", data)
	}
	if bar.Current != int64(len("hello world")) {
		t.Fatalf("Current = %d, want %d", bar.Current, len("hello world"))
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
}

func TestSpinnerStopBeforeStartIsSafe(t *testing.T) {
	animationState(t, false)

	spinner := NewSpinner("working")
	spinner.Stop()
	spinner.Stop()
	spinner.Start()
	spinner.Stop()
}

func TestSpinnerCanBeStoppedMoreThanOnce(t *testing.T) {
	animationState(t, false)

	spinner := NewSpinner("working")
	spinner.Start()
	spinner.Stop()
	spinner.Stop()
}

func TestSpinnerSkipsGoroutineWhenAnimationDisabled(t *testing.T) {
	animationState(t, false)

	spinner := NewSpinner("working")
	output := captureStderr(t, func() {
		spinner.Start()
		spinner.Stop()
	})

	if output != "" {
		t.Fatalf("stderr = %q, want no spinner output when animation is disabled", output)
	}
}

func TestSpinnerDrawsFramesAndClearsLineWhenTerminal(t *testing.T) {
	oldAnimation, oldColor := AnimationEnabled, ColorEnabled
	t.Cleanup(func() { AnimationEnabled, ColorEnabled = oldAnimation, oldColor })
	AnimationEnabled = true
	ColorEnabled = false

	path := filepath.Join(t.TempDir(), "stderr")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stderr
	os.Stderr = file
	t.Cleanup(func() { os.Stderr = original })

	spinner := NewSpinner("working")
	spinner.isTerminal = func(*os.File) bool { return true }
	spinner.Start()

	// Wait for the first frame; Stop joins the goroutine, so the wait is bounded.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if data, readErr := os.ReadFile(path); readErr == nil && len(data) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("spinner wrote no frames")
		}
		time.Sleep(5 * time.Millisecond)
	}
	spinner.Stop()
	os.Stderr = original
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	if !strings.Contains(output, "working") {
		t.Fatalf("output = %q, want the spinner prefix", output)
	}
	if !strings.HasSuffix(output, "\r\033[K") {
		t.Fatalf("output = %q, want the line cleared on Stop", output)
	}
}
