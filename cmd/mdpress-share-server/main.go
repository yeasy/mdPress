// mdpress-share-server is the sandboxed network process bundled with the Mac app.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/yeasy/mdpress/internal/bookshare"
)

const maxSnapshotBytes = 64 << 20

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, control io.Reader, status io.Writer) error {
	flags := flag.NewFlagSet("mdpress-share-server", flag.ContinueOnError)
	bind := flags.String("bind", "", "private IPv4 address and local network prefix")
	limit := flags.Int("max-visitors", 5, "maximum number of simultaneous visitors")
	duration := flags.Int("duration-seconds", 7200, "time before the share stops")
	allowLoopback := flags.Bool("allow-loopback", false, "allow a loopback-only listener for packaged smoke tests")
	if err := flags.Parse(args); err != nil {
		return err
	}
	prefix, err := netip.ParsePrefix(*bind)
	if err != nil || flags.NArg() != 0 || *limit < 1 || *limit > 20 || *duration < 1 || *duration > 7200 {
		return errors.New("invalid reading-share settings")
	}

	snapshot, err := readSnapshot(control)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		// After the snapshot the pipe carries no data. Closing it disarms sharing,
		// including when macOS kills the parent without running its cleanup.
		var unexpected [1]byte
		_, _ = io.ReadFull(control, unexpected[:])
		stop()
	}()
	encoder := json.NewEncoder(status)
	return bookshare.Serve(ctx, snapshot, bookshare.Options{
		MaxVisitors:   *limit,
		Duration:      time.Duration(*duration) * time.Second,
		Bind:          prefix,
		AllowLoopback: *allowLoopback,
	}, func(event bookshare.Event) error {
		return encoder.Encode(event)
	})
}

func readSnapshot(control io.Reader) ([]byte, error) {
	var size uint64
	if err := binary.Read(control, binary.BigEndian, &size); err != nil {
		return nil, fmt.Errorf("read snapshot length: %w", err)
	}
	if size == 0 || size > maxSnapshotBytes {
		return nil, errors.New("invalid snapshot size")
	}
	snapshot := make([]byte, int(size))
	if _, err := io.ReadFull(control, snapshot); err != nil {
		return nil, fmt.Errorf("read snapshot: %w", err)
	}
	return snapshot, nil
}
