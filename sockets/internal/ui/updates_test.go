package ui

import (
	"context"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

func TestBackgroundUpdateCanUseApplicationWithoutDeadlock(t *testing.T) {
	v := newView(false, "", false)
	screen := tcell.NewSimulationScreen("UTF-8")
	v.app.SetScreen(screen)
	v.screen = screen
	ready := make(chan struct{})
	first := true
	v.app.SetBeforeDrawFunc(func(tcell.Screen) bool {
		if first {
			first = false
			close(ready)
		}
		return false
	})
	stopped := make(chan error, 1)
	go func() { stopped <- v.app.Run() }()
	defer v.app.Stop()
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("UI did not start")
	}
	updated := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if !v.post(ctx, func() {
		v.app.SetFocus(v.detail)
		if v.app.GetFocus() != v.detail {
			t.Error("focus update failed")
		}
		close(updated)
	}) {
		t.Fatal("update rejected")
	}
	select {
	case <-updated:
	case <-ctx.Done():
		t.Fatal("UI update deadlocked")
	}
	if err := screen.PostEvent(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone)); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("UI did not stop")
	}
}
func TestBackgroundUpdateCancellationWithoutEventLoop(t *testing.T) {
	v := newView(false, "", false)
	for i := 0; i < cap(v.updates); i++ {
		v.updates <- func() {}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if v.post(ctx, func() { t.Error("canceled update executed") }) {
		t.Fatal("full update queue ignored cancellation")
	}
}
