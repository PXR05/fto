package daemon

import (
	"context"
	"testing"
	"time"

	"fto/internal/config"
)

func TestEventBusFanOutAndSlowSubscriber(t *testing.T) {
	bus := NewEventBus()
	defer bus.Close()

	fastCh, unsubFast := bus.Subscribe()
	defer unsubFast()

	slowCh, unsubSlow := bus.Subscribe()
	defer unsubSlow()

	for i := range 200 {
		bus.Publish(Event{
			Type: EventError,
			Data: ErrorEvent{Scope: "test", Message: "msg"},
		})
		if i == 0 {
			select {
			case <-fastCh:
			case <-time.After(time.Second):
				t.Fatal("fast subscriber timed out")
			}
		}
	}

	if len(slowCh) == 0 {
		t.Fatal("expected buffered events on slow subscriber")
	}
}

func TestDaemonSSEAndCancelTransfer(t *testing.T) {
	dir := t.TempDir()
	cfg := config.DefaultDaemonConfig()
	cfg.DeviceName = "sse-test"
	cfg.ListenHost = "127.0.0.1"
	cfg.ListenPort = 0
	cfg.EnableLAN = false
	cfg.EnableNATMap = false
	cfg.SignalURL = ""
	cfg.OutputDir = t.TempDir()

	d, err := New(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	cli := NewClient(dir)
	evCtx, evCancel := context.WithTimeout(ctx, 5*time.Second)
	defer evCancel()

	evCh, err := cli.SubscribeEvents(evCtx)
	if err != nil {
		t.Fatalf("SubscribeEvents: %v", err)
	}

	select {
	case ev := <-evCh:
		if ev.Type != EventDaemonStatus {
			t.Fatalf("expected initial daemon_status, got %q", ev.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial SSE status event")
	}

	cancelled := make(chan struct{}, 1)
	txCtx, txCancel := context.WithCancel(ctx)
	d.RegisterTransfer("tx-test-1", txCancel)
	go func() {
		<-txCtx.Done()
		cancelled <- struct{}{}
	}()

	if err := cli.CancelTransfer(ctx, "tx-test-1"); err != nil {
		t.Fatalf("CancelTransfer: %v", err)
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("expected registered transfer context to be canceled")
	}
	d.UnregisterTransfer("tx-test-1")

	d.PublishEvent(Event{
		Type: EventError,
		Data: ErrorEvent{Scope: "sse", Message: "boom"},
	})

	select {
	case ev := <-evCh:
		if ev.Type != EventError {
			t.Fatalf("expected error event, got %q", ev.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for published SSE event")
	}
}
