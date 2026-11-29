package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pacorocha/taskforge/internal/config"
	"github.com/pacorocha/taskforge/internal/shared/database"
)

const readinessTimeout = 200 * time.Millisecond

// DBPinger abstracts the database pool methods required by the HTTP layer and shutdown lifecycle.
type DBPinger interface {
	Ping(ctx context.Context) error
}

func main() {
	if err := run(); err != nil {
		slog.Error("application terminated with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dbPool, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer dbPool.Close()

	srv := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: newRouter(dbPool),
	}

	return serve(ctx, stop, srv, cfg.ShutdownTimeout)
}

func newRouter(db DBPinger) *gin.Engine {
	router := gin.New()
	router.Use(gin.Recovery())

	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	router.GET("/ready", func(c *gin.Context) {
		pingCtx, cancel := context.WithTimeout(c.Request.Context(), readinessTimeout)
		defer cancel()

		if err := db.Ping(pingCtx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	return router
}

func serve(ctx context.Context, stop context.CancelFunc, srv *http.Server, shutdownTimeout time.Duration) error {
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}

	return serveListener(ctx, stop, srv, ln, shutdownTimeout)
}

func serveListener(
	ctx context.Context,
	stop context.CancelFunc,
	srv *http.Server,
	ln net.Listener,
	shutdownTimeout time.Duration,
) error {
	serverErr := make(chan error, 1)
	go func() {
		serverErr <- srv.Serve(ln)
	}()

	var serveResult error
	serveExited := false

	// 1. Wait for either an OS termination signal or an unexpected server exit
	select {
	case err := <-serverErr:
		serveResult = err
		serveExited = true
		stop()
	case <-ctx.Done():
		stop()
	}

	// 2. Always attempt graceful HTTP shutdown so in-flight handlers finish before DB cleanup
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	shutdownErr := srv.Shutdown(shutdownCtx)
	if shutdownErr != nil {
		slog.Warn("graceful shutdown timed out, force-closing remaining connections", "error", shutdownErr)
		// 3. Force-close active connections if graceful shutdown times out
		if closeErr := srv.Close(); closeErr != nil {
			shutdownErr = errors.Join(shutdownErr, closeErr)
		}
	}

	// 4. Ensure the server goroutine has exited (if it hadn't already triggered termination)
	if !serveExited {
		serveResult = <-serverErr
	}

	// 5. Return any unexpected server or shutdown error
	if serveResult != nil && !errors.Is(serveResult, http.ErrServerClosed) {
		return errors.Join(serveResult, shutdownErr)
	}
	if shutdownErr != nil {
		return shutdownErr
	}

	slog.Info("Server HTTP finished successfully")
	return nil
}
