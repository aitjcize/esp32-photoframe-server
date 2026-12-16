package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
)

// runServer serves e on addr until ctx ends, then shuts down gracefully:
// it stops accepting connections, gives open requests up to grace to finish,
// and then runs each closer (for example the database's Close). It returns
// nil after a requested shutdown, or the error that stopped the server, joined
// with any closer errors. Closers run even when the server could not start.
func runServer(ctx context.Context, e *echo.Echo, addr string, grace time.Duration, closers ...func() error) error {
	startErr := make(chan error, 1)
	go func() { startErr <- e.Start(addr) }()

	var err error
	select {
	case err = <-startErr:
		// The server stopped on its own, for example because the port is taken.
	case <-ctx.Done():
		log.Printf("Shutting down: waiting up to %s for open requests", grace)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), grace)
		// A request still open after the grace period (a frame downloading over
		// a slow link) is cut off; the stop was still asked for, so not an error
		if shutdownErr := e.Shutdown(shutdownCtx); shutdownErr != nil {
			log.Printf("Graceful shutdown incomplete (%v); closing open connections", shutdownErr)
			_ = e.Close()
		}
		cancel()
		err = <-startErr
	}
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}

	for _, closeFn := range closers {
		if closeErr := closeFn(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}
	return err
}
