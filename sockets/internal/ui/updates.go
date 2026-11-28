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
	if v.screen != nil {
		retry := time.NewTicker(10 * time.Millisecond)
		defer retry.Stop()
		for v.screen.PostEvent(tcell.NewEventKey(updateKey, 0, tcell.ModNone)) != nil {
			select {
			case <-ctx.Done():
				return false
			case <-retry.C:
			}
		}
	}
	return true
}
func (v *view) drainUpdates() {
	for {
		select {
		case update := <-v.updates:
			update()
		default:
			return
		}
	}
}
