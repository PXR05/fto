package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fto/internal/config"
	"fto/internal/transfer"
)

func TestEngineLifecycleAndOneOffTransfer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cfgA := config.DefaultDaemonConfig()
	cfgA.DeviceName = "engine-a"
	cfgA.ListenHost = "127.0.0.1"
	cfgA.ListenPort = 0
	cfgA.EnableLAN = false
	cfgA.EnableNATMap = false
	cfgA.SignalURL = ""

	cfgB := config.DefaultDaemonConfig()
	cfgB.DeviceName = "engine-b"
	cfgB.ListenHost = "127.0.0.1"
	cfgB.ListenPort = 0
	cfgB.EnableLAN = false
	cfgB.EnableNATMap = false
	cfgB.SignalURL = ""

	outA := t.TempDir()
	outB := t.TempDir()

	engA, err := NewEngine(t.TempDir(), outA, cfgA)
	if err != nil {
		t.Fatal(err)
	}
	if err := engA.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer engA.Stop()

	engB, err := NewEngine(t.TempDir(), outB, cfgB)
	if err != nil {
		t.Fatal(err)
	}
	if err := engB.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer engB.Stop()

	if !engA.Status().Running {
		t.Fatal("expected engA running")
	}
	ticket, err := engA.PairTicket()
	if err != nil || ticket == "" {
		t.Fatalf("PairTicket failed: %v", err)
	}

	evCh, unsub := engA.Subscribe()
	defer unsub()

	srcPath := filepath.Join(t.TempDir(), "payload.bin")
	payload := bytes.Repeat([]byte("fto-engine-payload"), 512)
	if err := os.WriteFile(srcPath, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := transfer.NewPathFileSource(srcPath, "")
	if err != nil {
		t.Fatal(err)
	}

	oneOff, err := engA.HostOneOff(ctx, []transfer.FileSource{src}, false)
	if err != nil {
		t.Fatalf("HostOneOff: %v", err)
	}

	hostDone := make(chan error, 1)
	go func() {
		_, werr := oneOff.Wait(ctx)
		hostDone <- werr
	}()

	recvRes, err := engB.JoinOneOff(ctx, oneOff.Ticket, nil)
	if err != nil {
		t.Fatalf("JoinOneOff: %v", err)
	}
	if err := <-hostDone; err != nil {
		t.Fatalf("oneOff.Wait: %v", err)
	}

	got, err := os.ReadFile(recvRes.SavedPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("received payload mismatch")
	}

	sawProgress := false
	deadline := time.After(time.Second)
	for !sawProgress {
		select {
		case ev := <-evCh:
			if ev.Type == EventTransferProgress {
				sawProgress = true
			}
		case <-deadline:
			t.Fatal("expected transfer_progress event on engA EventBus")
		}
	}
}
