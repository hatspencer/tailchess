package ui

import (
	"sync"
	"time"
)

// LiveLoop redraws a block of rows in place while the caller works, and leaves the last
// frame in scrollback when stopped.
//
// It is the loop every live board here had written for itself: a LiveBlock, a ticker on the
// animation layer's cadence, a final frame on stop. frame is called from the loop's own
// goroutine, so the state it reads needs the caller's lock; it is called once more after
// stop, so the frame left behind is the finished state and not the last one that happened to
// be ticked.
//
// Decoration only. Where a block cannot be redrawn, off a terminal, under --json, captured
// or in a pane that paints no frames, nothing is drawn and stop is a no-op, so the caller
// prints its report exactly as it would have without the loop. Nothing a board shows may
// exist only on the board.
func LiveLoop(height int, frame func(elapsed time.Duration) []string) (stop func()) {
	if height <= 0 || !LiveBlockEnabled() {
		return func() {}
	}
	block := NewLiveBlock(height)
	started := time.Now()
	block.Draw(frame(0))

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer RestoreOnPanic()
		t := time.NewTicker(TickInterval())
		defer t.Stop()
		for {
			select {
			case <-done:
				block.Draw(frame(time.Since(started)))
				block.Done()
				return
			case <-t.C:
				block.Draw(frame(time.Since(started)))
			}
		}
	}()

	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			wg.Wait()
		})
	}
}
