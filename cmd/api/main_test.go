package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pacorocha/taskforge/internal/shared/database"
)

type mockDB struct {
	pingErr   error
	pingDelay time.Duration
	closed    atomic.Bool
}

func (m *mockDB) Ping(ctx context.Context) error {
	if m.pingDelay > 0 {
		select {
		case <-time.After(m.pingDelay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return m.pingErr
}

func (m *mockDB) Close() {
	m.closed.Store(true)
}

func TestHealthzEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	db := &mockDB{pingErr: errors.New("connection refused")}
	router := newRouter(db)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json response: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("expected status 'ok', got %q", body["status"])
	}
}

func TestReadyEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("returns 200 when database is reachable", func(t *testing.T) {
		db := &mockDB{}
		router := newRouter(db)

		req := httptest.NewRequest(http.MethodGet, "/ready", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}
	})

	t.Run("returns 503 when database ping fails immediately", func(t *testing.T) {
		db := &mockDB{pingErr: errors.New("dial tcp: connection refused")}
		router := newRouter(db)

		req := httptest.NewRequest(http.MethodGet, "/ready", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected status 503, got %d", rec.Code)
		}
	})

	t.Run("enforces readinessTimeout when database ping hangs", func(t *testing.T) {
		db := &mockDB{pingDelay: 2 * time.Second}
		router := newRouter(db)

		start := time.Now()
		req := httptest.NewRequest(http.MethodGet, "/ready", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		elapsed := time.Since(start)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected status 503 on timeout, got %d", rec.Code)
		}
		if elapsed < 180*time.Millisecond || elapsed > 500*time.Millisecond {
			t.Fatalf("expected timeout around %v, took %v", readinessTimeout, elapsed)
		}
	})
}

func TestGracefulShutdown_DrainsInFlightAndNoDeadlock(t *testing.T) {
	gin.SetMode(gin.TestMode)

	db := &mockDB{}
	router := newRouter(db)

	requestStarted := make(chan struct{})
	releaseRequest := make(chan struct{})
	router.GET("/slow", func(c *gin.Context) {
		close(requestStarted)
		<-releaseRequest
		if db.closed.Load() {
			t.Error("db.Close() ran before in-flight HTTP request completed")
		}
		c.JSON(http.StatusOK, gin.H{"done": true})
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind ephemeral port: %v", err)
	}

	srv := &http.Server{Handler: router}
	ctx, cancel := context.WithCancel(context.Background())

	serveDone := make(chan error, 1)
	go func() {
		defer db.Close()
		serveDone <- serveListener(ctx, cancel, srv, ln, 2*time.Second)
	}()

	clientResp := make(chan *http.Response, 1)
	clientErr := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/slow")
		if err != nil {
			clientErr <- err
			return
		}
		clientResp <- resp
	}()

	<-requestStarted
	cancel()

	select {
	case err := <-serveDone:
		t.Fatalf("server exited prematurely while request was still in flight: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(releaseRequest)

	select {
	case err := <-clientErr:
		t.Fatalf("client request failed during graceful shutdown: %v", err)
	case resp := <-clientResp:
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 from in-flight request, got %d", resp.StatusCode)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for client response")
	}

	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatalf("expected nil shutdown error, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("deadlock: serveListener did not exit after request completed")
	}

	if !db.closed.Load() {
		t.Fatal("expected db.Close() to be called after server shutdown")
	}
}

func TestGracefulShutdown_ForceClosesOnTimeout(t *testing.T) {
	gin.SetMode(gin.TestMode)

	db := &mockDB{}
	router := newRouter(db)

	requestStarted := make(chan struct{})
	handlerObservedCancel := make(chan struct{})

	router.GET("/cancellable-hang", func(c *gin.Context) {
		close(requestStarted)
		<-c.Request.Context().Done()
		close(handlerObservedCancel)
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind ephemeral port: %v", err)
	}

	srv := &http.Server{Handler: router}
	ctx, cancel := context.WithCancel(context.Background())

	serveDone := make(chan error, 1)
	go func() {
		defer db.Close()
		serveDone <- serveListener(ctx, cancel, srv, ln, 50*time.Millisecond)
	}()

	go http.Get("http://" + ln.Addr().String() + "/cancellable-hang") //nolint:errcheck
	<-requestStarted

	cancel()

	select {
	case err := <-serveDone:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("deadlock: serveListener hung past shutdown timeout")
	}

	select {
	case <-handlerObservedCancel:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected srv.Close() to cancel handler request context")
	}
}

// failingAcceptListener delegates real connections first, then fails Accept() to simulate
// a mid-flight listener error while an HTTP handler is actively executing.
type failingAcceptListener struct {
	net.Listener
	failAccept chan error
	unblock    chan struct{}
}

func (l *failingAcceptListener) Accept() (net.Conn, error) {
	select {
	case err := <-l.failAccept:
		return nil, err
	default:
	}
	conn, err := l.Listener.Accept()
	if err != nil {
		select {
		case errFromChan := <-l.failAccept:
			return nil, errFromChan
		default:
			return nil, err
		}
	}
	return conn, nil
}

func TestUnexpectedServeError_StillShutsDownGracefullyBeforeDBClose(t *testing.T) {
	gin.SetMode(gin.TestMode)

	db := &mockDB{}
	router := newRouter(db)

	requestStarted := make(chan struct{})
	releaseRequest := make(chan struct{})

	router.GET("/inflight", func(c *gin.Context) {
		close(requestStarted)
		<-releaseRequest
		if db.closed.Load() {
			t.Error("db.Close() ran before in-flight request finished after listener error")
		}
		c.Status(http.StatusOK)
	})

	baseLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind ephemeral port: %v", err)
	}

	ln := &failingAcceptListener{
		Listener:   baseLn,
		failAccept: make(chan error, 1),
	}

	srv := &http.Server{Handler: router}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serveDone := make(chan error, 1)
	go func() {
		defer db.Close()
		serveDone <- serveListener(ctx, cancel, srv, ln, 2*time.Second)
	}()

	clientDone := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + baseLn.Addr().String() + "/inflight")
		if err != nil {
			clientDone <- err
			return
		}
		resp.Body.Close()
		clientDone <- nil
	}()

	// Wait until the request is actively inside the handler
	<-requestStarted

	// Force Serve() to fail with an unexpected accept error
	acceptErr := errors.New("simulated listener failure")
	ln.failAccept <- acceptErr
	_ = baseLn.Close()

	// serveListener must NOT return yet because the in-flight request is still running
	select {
	case err := <-serveDone:
		t.Fatalf("serveListener returned before in-flight request finished: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	// Let the active handler finish
	close(releaseRequest)

	if err := <-clientDone; err != nil {
		t.Fatalf("in-flight client request failed: %v", err)
	}

	// Now serveListener should complete and return the original listener error
	select {
	case err := <-serveDone:
		if !errors.Is(err, acceptErr) {
			t.Fatalf("expected acceptErr, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("serveListener did not return after in-flight request finished")
	}

	if !db.closed.Load() {
		t.Fatal("expected db.Close() to run after serveListener completed")
	}
}

func TestServe_InvalidListenAddressReturnsError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	srv := &http.Server{
		Addr:    "invalid-host:99999",
		Handler: newRouter(&mockDB{}),
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	err := serve(ctx, cancel, srv, time.Second)
	if err == nil {
		t.Fatal("expected error for invalid listen address, got nil")
	}
}

// 2. Server failure with active request -> Cleanup is initiated
func TestServeListener_ServerFailureWithActiveRequestInitiatesCleanup(t *testing.T) {
	gin.SetMode(gin.TestMode)

	db := &mockDB{}
	router := newRouter(db)

	requestStarted := make(chan struct{})
	releaseRequest := make(chan struct{})

	router.GET("/work", func(c *gin.Context) {
		close(requestStarted)
		<-releaseRequest
		if db.closed.Load() {
			t.Error("cleanup ran prematurely before active request finished")
		}
		c.Status(http.StatusOK)
	})

	baseLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind ephemeral port: %v", err)
	}

	ln := &failingAcceptListener{
		Listener:   baseLn,
		failAccept: make(chan error, 1),
	}

	srv := &http.Server{Handler: router}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serveDone := make(chan error, 1)
	go func() {
		defer db.Close()
		serveDone <- serveListener(ctx, cancel, srv, ln, 2*time.Second)
	}()

	clientDone := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + baseLn.Addr().String() + "/work")
		if err != nil {
			clientDone <- err
			return
		}
		resp.Body.Close()
		clientDone <- nil
	}()

	<-requestStarted

	// Simulate listener crash while request is active
	acceptErr := errors.New("accept failed")
	ln.failAccept <- acceptErr
	_ = baseLn.Close()

	// Complete the active request so graceful cleanup can finish
	close(releaseRequest)

	if err := <-clientDone; err != nil {
		t.Fatalf("active request failed: %v", err)
	}

	select {
	case err := <-serveDone:
		if !errors.Is(err, acceptErr) {
			t.Fatalf("expected listener error %v, got %v", acceptErr, err)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for cleanup after server failure")
	}

	if !db.closed.Load() {
		t.Fatal("expected deferred DB cleanup to execute after server shutdown")
	}
}

// 3. Shutdown timeout -> Remaining connections are force-closed
func TestServeListener_ShutdownTimeoutForceClosesRemainingConnections(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	requestStarted := make(chan struct{})
	unblockHandler := make(chan struct{})
	defer close(unblockHandler)

	// Handler ignores context cancellation to keep the TCP connection open past ShutdownTimeout
	router.GET("/stubborn", func(c *gin.Context) {
		close(requestStarted)
		<-unblockHandler
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind ephemeral port: %v", err)
	}

	srv := &http.Server{Handler: router}
	ctx, cancel := context.WithCancel(context.Background())

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- serveListener(ctx, cancel, srv, ln, 50*time.Millisecond)
	}()

	// Open a raw TCP connection and send an HTTP request so we can observe socket closure
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("failed to dial server: %v", err)
	}
	defer conn.Close()

	if _, err := conn.Write([]byte("GET /stubborn HTTP/1.1\r\nHost: localhost\r\n\r\n")); err != nil {
		t.Fatalf("failed to write HTTP request: %v", err)
	}

	<-requestStarted
	cancel() // Trigger shutdown with 50ms timeout

	select {
	case err := <-serveDone:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("serveListener did not return after shutdown timeout")
	}

	// Verify the client TCP connection was forcibly closed (Read returns EOF or reset error)
	_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	buf := make([]byte, 1)
	if _, err := conn.Read(buf); err == nil {
		t.Fatal("expected remaining client connection to be force-closed, but read succeeded")
	}
}

// 4. Request cancellation -> Handler observes canceled context
func TestRouter_HandlerObservesCanceledRequestContext(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := newRouter(&mockDB{})
	handlerStarted := make(chan struct{})
	contextCanceled := make(chan struct{})

	router.GET("/watch-cancel", func(c *gin.Context) {
		close(handlerStarted)
		<-c.Request.Context().Done()
		close(contextCanceled)
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind ephemeral port: %v", err)
	}

	srv := &http.Server{Handler: router}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- serveListener(ctx, cancel, srv, ln, time.Second)
	}()

	reqCtx, cancelReq := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "http://"+ln.Addr().String()+"/watch-cancel", nil)
	if err != nil {
		t.Fatalf("failed to build request: %v", err)
	}

	go http.DefaultClient.Do(req) //nolint:errcheck

	<-handlerStarted
	cancelReq() // Client aborts the request mid-flight

	select {
	case <-contextCanceled:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("handler did not observe canceled request context")
	}

	cancel()
	<-serveDone
}

// 5. Database unavailable -> API still starts
func TestAPIStartsWhenDatabaseUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Point to an unused local port where no PostgreSQL server is listening
	unreachableDSN := "postgres://user:pass@127.0.0.1:1/taskforge?sslmode=disable"
	dbPool, err := database.Connect(ctx, unreachableDSN)
	if err != nil {
		t.Fatalf("expected database.Connect to succeed lazily without PostgreSQL running, got: %v", err)
	}
	defer dbPool.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind ephemeral port: %v", err)
	}

	srv := &http.Server{Handler: newRouter(dbPool)}
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- serveListener(ctx, cancel, srv, ln, time.Second)
	}()

	baseURL := "http://" + ln.Addr().String()

	// Liveness probe must succeed immediately
	healthResp, err := http.Get(baseURL + "/health")
	if err != nil {
		t.Fatalf("API failed to respond on /health: %v", err)
	}
	healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /health, got %d", healthResp.StatusCode)
	}

	// Readiness probe must report 503 Service Unavailable cleanly rather than crashing
	readyResp, err := http.Get(baseURL + "/ready")
	if err != nil {
		t.Fatalf("API failed to respond on /ready: %v", err)
	}
	readyResp.Body.Close()
	if readyResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 from /ready when DB is unavailable, got %d", readyResp.StatusCode)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("unexpected shutdown error: %v", err)
	}
}
