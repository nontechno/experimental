package ui

import (
	"context"
	"time"

	"github.com/gdamore/tcell/v2"
)

// Use a nonblocking screen wake-up, rather than QueueUpdateDraw, whose wait
// cannot be canceled when tview's event loop exits. Only the UI runs callbacks.
const updateKey tcell.Key = -1000

func (v *view) post(ctx context.Context, update func()) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	select {
	case <-ctx.Done():
		return false
	default:
	}
	select {
	case v.updates <- update:
	case <-ctx.Done():
		return false
	}
	return v.wake(ctx)
}

func (v *view) wake(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if v.screen == nil {
		return true
	}
	retry := time.NewTicker(10 * time.Millisecond)
	defer retry.Stop()
	for v.screen.PostEvent(tcell.NewEventKey(updateKey, 0, tcell.ModNone)) != nil {
		select {
		case <-ctx.Done():
			return false
		case <-retry.C:
		}
	}
	return true
}

func (v *view) drainUpdates() {
	// Check report results before refreshes; a busy queue must neither lose a
	// completion nor starve input indefinitely.
	if d := v.reportPopup; d != nil {
		select {
		case result := <-d.results:
			d.finish(result)
		default:
		}
	}
	for i := 0; i < cap(v.updates); i++ {
		select {
		case update := <-v.updates:
			update()
		default:
			return
		}
	}
}
