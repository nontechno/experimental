package ui

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

type blockedScreen struct {
	tcell.Screen
	release <-chan struct{}
}

func (s blockedScreen) Show() { <-s.release }
func TestTerminalWatchdogProtectsStuckBackend(t *testing.T) {
	expired := make(chan struct{})
	release := make(chan struct{})
	returned := make(chan struct{})
	s := terminalScreen{Screen: blockedScreen{release: release}, timeout: 30 * time.Millisecond, expire: func() { close(expired) }}
	go func() { s.Show(); close(returned) }()
	select {
	case <-expired:
	case <-time.After(time.Second):
		t.Fatal("stuck terminal I/O was not detected")
	}
	close(release)
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("backend test did not finish")
	}
}
