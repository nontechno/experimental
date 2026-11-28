package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"sockets/internal/discovery"
	"sockets/internal/ui"
	"sockets/internal/worker"
)

func main() {
	discovery.RunNamespaceHelper()
	flagCtx, flagCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer flagCancel()
	flag.CommandLine.SetOutput(commandOutput{flagCtx})
	interval := flag.Duration("interval", 2*time.Second, "automatic refresh interval (0 disables)")
	all := flag.Bool("all", false, "also show connected and unnamed sockets")
	jsonOutput := flag.Bool("json", false, "print a single JSON snapshot and exit")
	filter := flag.String("filter", "", "initial case-insensitive text filter")
	light := flag.Bool("light", false, "use a light terminal UI theme")
	flag.Parse()
	if flag.NArg() != 0 || *interval < 0 {
		diagnostic("usage: sockets [-interval 2s] [-all] [-json] [-filter text] [-light]\n")
		os.Exit(2)
	}
	if runtime.GOOS != "linux" {
		diagnostic("sockets requires Linux\n")
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	if *jsonOutput {
		var snapshot discovery.Snapshot
		snapshot, err = discovery.Scan(ctx, "/proc", *all)
		if err == nil {
			var data []byte
			data, err = json.MarshalIndent(snapshot, "", "  ")
			if err == nil {
				err = worker.Write(ctx, 10*time.Second, os.Stdout, append(data, '\n'))
			}
		}
	} else {
		err = ui.Run(ctx, *interval, *all, *filter, *light)
	}
	if err != nil {
		diagnostic(fmt.Sprintln("sockets:", err))
		os.Exit(1)
	}
}

type commandOutput struct{ ctx context.Context }

func (w commandOutput) Write(p []byte) (int, error) {
	if err := worker.Write(w.ctx, 2*time.Second, os.Stderr, p); err != nil {
		return 0, err
	}
	return len(p), nil
}
func diagnostic(message string) {
	_ = worker.Write(context.Background(), time.Second, os.Stderr, []byte(message))
}
