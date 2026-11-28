package worker

import (
	"context"
	"io"
	"time"
)

// Write bounds caller latency even for a regular-file write, for which Go's
// file deadlines are unsupported. It is used for CLI streams; the process
// exits on timeout. Slots cap outstanding native calls if the kernel stalls.
func Write(ctx context.Context, timeout time.Duration, w io.Writer, data []byte) error {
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
	copyData := append([]byte(nil), data...)
	done := make(chan error, 1)
	go func() {
		defer func() { <-slots }()
		n, err := w.Write(copyData)
		if err == nil && n != len(copyData) {
			err = io.ErrShortWrite
		}
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
