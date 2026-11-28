package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"
	"time"
)

func init() {
	Register("test-echo", func(raw json.RawMessage) (any, error) { return string(raw), nil })
	Register("test-block", func(json.RawMessage) (any, error) { select {} })
}
func TestDeadlineAndCancellation(t *testing.T) {
	for i := 0; i < 6; i++ {
		var output = "untouched"
		started := time.Now()
		err := Call(context.Background(), 50*time.Millisecond, "test-block", nil, &output)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > time.Second {
			t.Fatalf("deadline not enforced: %v", err)
		}
		if output != "untouched" {
			t.Fatal("canceled worker mutated output")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var output string
	if err := Call(ctx, time.Second, "test-echo", "value", &output); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := Call(context.Background(), 3*time.Second, "test-echo", "value", &output); err != nil || output != `"value"` {
		t.Fatalf("capacity not recovered: %s %v", output, err)
	}
}
func TestBlockedStreamWriteHasDeadline(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	err = Write(context.Background(), 50*time.Millisecond, writer, make([]byte, 1<<20))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	// Release the OS write; the bounded caller has already returned.
	reader.Close()
}
func TestResponseBudget(t *testing.T) {
	b := cappedBuffer{limit: 4}
	if _, err := b.Write([]byte("1234")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write([]byte("5")); err == nil || b.Len() != 4 {
		t.Fatal("output cap not enforced")
	}
	if err := Write(context.Background(), time.Second, shortWriter{}, []byte("abc")); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal(err)
	}
}

type shortWriter struct{}

func (shortWriter) Write([]byte) (int, error) { return 0, nil }
