package cli

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mattn/go-isatty"
)

// progress is a stderr-only "phase… Ns" indicator so long model calls do not
// look frozen (PLAN Phase 5 "CLI UX for long waits", pulled forward). On a
// TTY it rewrites a single line in place once a second; on non-TTY stderr
// (pipes, logs) it prints one line per phase change instead. stdout is never
// touched, so the command output stays pipeable.
type progress struct {
	mu      sync.Mutex
	isTTY   bool
	start   time.Time
	label   string
	running bool
	lastLen int

	ticker *time.Ticker
	doneCh chan struct{}
	wg     sync.WaitGroup
}

func newProgress() *progress {
	return &progress{isTTY: isatty.IsTerminal(os.Stderr.Fd())}
}

// begin starts the indicator with an initial phase label.
func (p *progress) begin(label string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running {
		return
	}
	p.running = true
	p.start = time.Now()
	p.label = label
	if p.isTTY {
		p.renderLocked()
		p.ticker = time.NewTicker(time.Second)
		p.doneCh = make(chan struct{})
		p.wg.Add(1)
		go p.loop()
	} else {
		fmt.Fprintf(os.Stderr, "%s...\n", p.label)
	}
}

// setLabel switches the displayed phase. Repeated identical labels are
// ignored, so a phase that stays live (e.g. a long decode) does not reprint.
func (p *progress) setLabel(label string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.running || p.label == label {
		return
	}
	p.label = label
	if p.isTTY {
		p.renderLocked()
	} else {
		fmt.Fprintf(os.Stderr, "%s...\n", label)
	}
}

// stop ends the indicator and prints the total duration when it was
// meaningful (>= 2 s, so instant attach paths stay quiet).
func (p *progress) stop() {
	p.mu.Lock()
	if !p.running {
		p.mu.Unlock()
		return
	}
	p.running = false
	elapsed := time.Since(p.start)
	if p.isTTY {
		close(p.doneCh)
	}
	p.mu.Unlock()

	if p.isTTY {
		p.wg.Wait()
		p.mu.Lock()
		if p.lastLen > 0 {
			fmt.Fprint(os.Stderr, "\r"+strings.Repeat(" ", p.lastLen)+"\r")
			p.lastLen = 0
		}
		p.mu.Unlock()
	}
	if elapsed >= 2*time.Second {
		fmt.Fprintf(os.Stderr, "done in %s\n", elapsed.Round(time.Second))
	}
}

// renderLocked rewrites the current line in place. Caller holds p.mu.
func (p *progress) renderLocked() {
	line := fmt.Sprintf("%s... %s", p.label, time.Since(p.start).Round(time.Second))
	if p.lastLen > 0 {
		fmt.Fprint(os.Stderr, "\r"+strings.Repeat(" ", p.lastLen)+"\r")
	}
	fmt.Fprint(os.Stderr, line)
	p.lastLen = len(line)
}

// loop redraws once a second until stop() closes doneCh.
func (p *progress) loop() {
	defer p.wg.Done()
	for {
		select {
		case <-p.ticker.C:
			p.mu.Lock()
			if p.running {
				p.renderLocked()
			}
			p.mu.Unlock()
		case <-p.doneCh:
			p.ticker.Stop()
			return
		}
	}
}
