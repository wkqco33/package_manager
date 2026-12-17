package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// AnimationEnabled turns off spinner/progress output for non-interactive output.
var AnimationEnabled = true

// outputMu serializes terminal output so it does not interleave during parallel installs.
var outputMu sync.Mutex

const renderInterval = 100 * time.Millisecond

// ProgressBar is a data-oriented struct (progress display)
type ProgressBar struct {
	Total      int64
	Current    int64
	Width      int
	Prefix     string
	lastRender time.Time
}

// NewProgressBar returns an initialized ProgressBar.
func NewProgressBar(total int64, width int, prefix string) *ProgressBar {
	return &ProgressBar{
		Total:   total,
		Current: 0,
		Width:   width,
		Prefix:  prefix,
	}
}

// Update updates progress data and redraws the screen every renderInterval.
func (p *ProgressBar) Update(current int64) {
	p.Current = current
	if !AnimationEnabled {
		return
	}
	if p.Total > 0 && p.Current > p.Total {
		p.Current = p.Total
	}
	if time.Since(p.lastRender) >= renderInterval {
		p.Render()
		p.lastRender = time.Now()
	}
}

// Increment advances the progress by 1.
func (p *ProgressBar) Increment() {
	p.Update(p.Current + 1)
}

// Finish sets progress to 100% and moves to a new line. It handles rendering and the newline atomically while holding outputMu.
func (p *ProgressBar) Finish() {
	if !AnimationEnabled {
		return
	}
	outputMu.Lock()
	defer outputMu.Unlock()
	if p.Total > 0 {
		p.Current = p.Total
	}
	p.render()
	fmt.Fprintln(os.Stderr)
}

// Render acquires outputMu and writes the current state to the screen.
func (p *ProgressBar) Render() {
	if !AnimationEnabled {
		return
	}
	outputMu.Lock()
	defer outputMu.Unlock()
	p.render()
}

// render performs the actual output without a mutex. It must be called while holding outputMu.
func (p *ProgressBar) render() {
	if p.Total <= 0 {
		// Output format when the progress total is unknown (e.g. simple byte counts)
		fmt.Fprintf(os.Stderr, "\r\033[K%s %d bytes", Info(p.Prefix), p.Current)
		return
	}

	percent := float64(p.Current) / float64(p.Total) * 100
	completedWidth := int(float64(p.Width) * (float64(p.Current) / float64(p.Total)))

	// Progress bar characters: ▰ (filled), ▱ (empty)
	completed := strings.Repeat("▰", completedWidth)
	empty := strings.Repeat("▱", p.Width-completedWidth)

	// \r: move the cursor to the start of the line
	// \033[K: clear from the cursor position to the end of the line
	fmt.Fprintf(os.Stderr, "\r\033[K%s  %s%s%s %3.0f%% %s",
		Label(p.Prefix),
		Highlight(completed),
		Muted(empty),
		Reset,
		percent,
		Muted(fmt.Sprintf("(%d/%d)", p.Current, p.Total)),
	)
}

// Spinner animation frames
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Spinner struct (used when progress cannot be known, such as downloads)
type Spinner struct {
	CurrentIdx  int
	Prefix      string
	StopChan    chan struct{}
	doneChan    chan struct{}
	startedChan chan struct{}
	startOnce   sync.Once
	stopOnce    sync.Once
	// animated records whether Start actually printed frames, so Stop only
	// clears the line when something was drawn.
	animated bool
	// isTerminal reports whether frames can be drawn; NewSpinner wires the
	// default and tests inject their own decision.
	isTerminal func(*os.File) bool
}

// NewSpinner creates a new Spinner struct.
func NewSpinner(prefix string) *Spinner {
	return &Spinner{
		CurrentIdx:  0,
		Prefix:      prefix,
		StopChan:    make(chan struct{}),
		doneChan:    make(chan struct{}),
		startedChan: make(chan struct{}),
		isTerminal:  isTerminal,
	}
}

// Start prints the spinner via a goroutine. Channel data controls the shutdown flow.
func (s *Spinner) Start() {
	s.startOnce.Do(func() {
		if !AnimationEnabled || s.isTerminal == nil || !s.isTerminal(os.Stderr) {
			close(s.startedChan)
			close(s.doneChan)
			return
		}
		s.animated = true
		select {
		case <-s.StopChan:
			close(s.startedChan)
			close(s.doneChan)
			return
		default:
		}
		close(s.startedChan)
		go func() {
			defer close(s.doneChan)
			ticker := time.NewTicker(80 * time.Millisecond)
			defer ticker.Stop()

			for {
				select {
				case <-s.StopChan:
					return
				default:
				}

				outputMu.Lock()
				fmt.Fprintf(os.Stderr, "\r\033[K%s %s", Accent(spinnerFrames[s.CurrentIdx]), Muted(s.Prefix))
				outputMu.Unlock()
				s.CurrentIdx = (s.CurrentIdx + 1) % len(spinnerFrames)

				select {
				case <-s.StopChan:
					return
				case <-ticker.C:
				}
			}
		}()
	})
}

// Stop closes the channel to stop the spinner and clears the current line.
func (s *Spinner) Stop() {
	s.stopOnce.Do(func() {
		close(s.StopChan)
		select {
		case <-s.startedChan:
			<-s.doneChan
		default:
			return
		}
		if !s.animated {
			return
		}
		outputMu.Lock()
		fmt.Fprint(os.Stderr, "\r\033[K")
		outputMu.Unlock()
	})
}

func isTerminal(file *os.File) bool {
	if file == nil {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// ProgressReader is a wrapper around io.Reader that updates the ProgressBar on each read.
type ProgressReader struct {
	Reader io.ReadCloser
	Bar    *ProgressBar
}

func (pr *ProgressReader) Read(p []byte) (n int, err error) {
	n, err = pr.Reader.Read(p)
	if n > 0 {
		pr.Bar.Update(pr.Bar.Current + int64(n))
	}
	return
}

func (pr *ProgressReader) Close() error {
	pr.Bar.Finish()
	return pr.Reader.Close()
}
