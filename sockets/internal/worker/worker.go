// Package worker isolates potentially blocking OS/filesystem work. Contexts
// cannot interrupt regular-file stat/read/fsync or NSS calls. A disposable
// process lets the caller enforce its deadline without abandoning unbounded
// numbers of goroutines or waiting for an uninterruptible kernel syscall.
package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"time"
)

const flag = "--internal-bounded-job"
const MaxBytes = 64 << 20

var slots = make(chan struct{}, 4)

type response struct {
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
	Kind  string          `json:"kind,omitempty"`
}

// Register must be called during init. Only the matching private re-exec is
// handled, before test flags or the public command line are parsed.
func Register(name string, handle func(json.RawMessage) (any, error)) {
	if len(os.Args) != 3 || os.Args[1] != flag || os.Args[2] != name {
		return
	}
	// This independent watchdog also protects a helper if its parent disappears.
	timer := time.AfterFunc(30*time.Second, func() { os.Exit(124) })
	defer timer.Stop()
	var request json.RawMessage
	err := json.NewDecoder(io.LimitReader(os.Stdin, MaxBytes+1)).Decode(&request)
	var value any
	if err == nil && len(request) > MaxBytes {
		err = fmt.Errorf("job input exceeds %d bytes", MaxBytes)
	}
	if err == nil {
		value, err = handle(request)
	}
	r := response{}
	if err == nil {
		r.Data, err = json.Marshal(value)
	}
	if err != nil {
		r.Error = err.Error()
		switch {
		case errors.Is(err, fs.ErrExist):
			r.Kind = "exists"
		case errors.Is(err, fs.ErrPermission):
			r.Kind = "permission"
		case errors.Is(err, fs.ErrNotExist):
			r.Kind = "not-exist"
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

type remoteError struct {
	text  string
	cause error
}

func (e *remoteError) Error() string { return e.text }
func (e *remoteError) Unwrap() error { return e.cause }

type cappedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, fmt.Errorf("job response exceeds %d bytes", b.limit)
	}
	return b.Buffer.Write(p)
}

// Call bounds the entire job, including process start, pipes and wait. Slots
// are held until OS cleanup finishes, even after cancellation. A stuck kernel
// task can therefore exhaust capacity, but cannot accumulate on each refresh.
func Call(ctx context.Context, timeout time.Duration, name string, input any, output any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	type outcome struct {
		err   error
		value reflect.Value
	}
	done := make(chan outcome, 1)
	finish := func(err error) { done <- outcome{err: err} }
	go func() {
		defer func() { <-slots }()
		data, err := json.Marshal(input)
		if err != nil {
			finish(err)
			return
		}
		if len(data) > MaxBytes {
			finish(fmt.Errorf("job input exceeds %d bytes", MaxBytes))
			return
		}
		cmd := exec.CommandContext(ctx, executablePath(), flag, name)
		configure(cmd)
		cmd.WaitDelay = 100 * time.Millisecond
		cmd.Stdin = bytes.NewReader(data)
		stdout := &cappedBuffer{limit: MaxBytes}
		stderr := &cappedBuffer{limit: 32 << 10}
		cmd.Stdout, cmd.Stderr = stdout, stderr
		// Linux Pdeathsig follows the creating thread, not just its process.
		// Keep that thread alive until the child has been reaped.
		runtime.LockOSThread()
		runErr := cmd.Run()
		runtime.UnlockOSThread()
		if err := runErr; err != nil {
			if ctx.Err() != nil {
				err = ctx.Err()
			} else {
				err = fmt.Errorf("%s job: %w (%s)", name, err, stderr.String())
			}
			finish(err)
			return
		}
		var result response
		if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
			finish(fmt.Errorf("%s response: %w", name, err))
			return
		}
		if result.Error != "" {
			var cause error
			switch result.Kind {
			case "exists":
				cause = fs.ErrExist
			case "permission":
				cause = fs.ErrPermission
			case "not-exist":
				cause = fs.ErrNotExist
			}
			finish(&remoteError{result.Error, cause})
			return
		}
		// Decode into a private value: a canceled caller must never observe later
		// mutation through its output pointer. The caller copies only on success.
		target := reflect.ValueOf(output)
		if target.Kind() != reflect.Pointer || target.IsNil() {
			finish(fmt.Errorf("job output must be a non-nil pointer"))
			return
		}
		private := reflect.New(target.Elem().Type())
		if err := json.Unmarshal(result.Data, private.Interface()); err != nil {
			finish(err)
			return
		}
		done <- outcome{value: private.Elem()}
	}()
	select {
	case result := <-done:
		if err := ctx.Err(); err != nil {
			return err
		}
		if result.err == nil {
			reflect.ValueOf(output).Elem().Set(result.value)
		}
		return result.err
	case <-ctx.Done():
		return ctx.Err()
	}
}
