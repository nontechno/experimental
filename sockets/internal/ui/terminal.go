package ui

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"sockets/internal/worker"

	"github.com/gdamore/tcell/v2"
	"github.com/gdamore/tcell/v2/terminfo"
)

func init() {
	worker.Register("terminfo", func(raw json.RawMessage) (any, error) {
		var name string
		if err := json.Unmarshal(raw, &name); err != nil {
			return nil, err
		}
		// tcell's fallback may run infocmp. Isolate it with the same process-group
		// deadline as other external jobs, rather than running it on the UI thread.
		return tcell.LookupTerminfo(name)
	})
}

func newTerminalScreen(ctx context.Context) (*terminalScreen, error) {
	ti, err := terminfo.LookupTerminfo(os.Getenv("TERM"))
	if err != nil {
		var dynamic terminfo.Terminfo
		if err = worker.Call(ctx, 3*time.Second, "terminfo", os.Getenv("TERM"), &dynamic); err != nil {
			return nil, err
		}
		ti = &dynamic
	}
	screen, err := tcell.NewTerminfoScreenFromTtyTerminfo(nil, ti)
	if err != nil {
		return nil, err
	}
	return &terminalScreen{Screen: screen, timeout: 5 * time.Second, expire: func() { os.Exit(124) }}, nil
}

// Unlike job I/O, a live terminal cannot be abandoned and reused safely after
// timeout: its state may still be changing. A watchdog terminates the process
// on a stuck terminal operation. Idle keyboard input is intentionally exempt;
// Fini (which cancels input) is guarded. Never perform blocking error output
// inside the watchdog itself.
type terminalScreen struct {
	tcell.Screen
	timeout   time.Duration
	expire    func()
	initError error
}

func (s *terminalScreen) guard() func() {
	timer := time.AfterFunc(s.timeout, s.expire)
	return func() { timer.Stop() }
}
func (s *terminalScreen) Init() error {
	defer s.guard()()
	s.initError = s.Screen.Init()
	return s.initError
}
func (s *terminalScreen) Fini()            { defer s.guard()(); s.Screen.Fini() }
func (s *terminalScreen) Show()            { defer s.guard()(); s.Screen.Show() }
func (s *terminalScreen) Sync()            { defer s.guard()(); s.Screen.Sync() }
func (s *terminalScreen) Size() (int, int) { defer s.guard()(); return s.Screen.Size() }
func (s *terminalScreen) EnableMouse(flags ...tcell.MouseFlags) {
	defer s.guard()()
	s.Screen.EnableMouse(flags...)
}
func (s *terminalScreen) DisableMouse()         { defer s.guard()(); s.Screen.DisableMouse() }
func (s *terminalScreen) EnablePaste()          { defer s.guard()(); s.Screen.EnablePaste() }
func (s *terminalScreen) DisablePaste()         { defer s.guard()(); s.Screen.DisablePaste() }
func (s *terminalScreen) SetTitle(title string) { defer s.guard()(); s.Screen.SetTitle(title) }
