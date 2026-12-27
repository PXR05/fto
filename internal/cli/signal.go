package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"time"

	"fto/internal/signaling"
)

func runSignal(args []string) int {
	fs := flag.NewFlagSet("fto signal", flag.ContinueOnError)
	addr := fs.String("addr", ":3000", "Listen address for the optional HTTP signaling server")
	ttl := fs.Duration("ttl", 10*time.Minute, "Session expiration TTL")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	srv := signaling.NewSignalServer(*addr, *ttl)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	fmt.Printf("fto signaling server listening on %s (TTL %s), tickets only, no file relay\n", *addr, *ttl)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(os.Stderr, "signal server error: %v\n", err)
		return 1
	}
	return 0
}
