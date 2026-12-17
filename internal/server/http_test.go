package server

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/giantswarm/mcp-toolkit/httpx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/workspace-manager/internal/api"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv, err := New(Config{Addr: "127.0.0.1:0"}, api.NewMCPServer(api.Config{}, "test"), quiet())
	require.NoError(t, err)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func postMCP(t *testing.T, url, session, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/mcp", strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// The endpoint is stateless: initialize hands out no session ID and any
// replica answers the next request, so the chart may run two replicas behind
// one Service and muster's requests land on either.
func TestAnyReplicaAnswers(t *testing.T) {
	a, b := newTestServer(t), newTestServer(t)

	for _, version := range []string{"2025-11-25", "2025-06-18", "2025-03-26"} {
		t.Run(version, func(t *testing.T) {
			initialize := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":%q,"capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`, version)
			response := postMCP(t, a.URL, "", initialize)
			require.Equal(t, http.StatusOK, response.StatusCode)
			require.Empty(t, response.Header.Get("Mcp-Session-Id"))
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			require.Contains(t, string(body), `"protocolVersion":"`+version+`"`)
			response = postMCP(t, b.URL, "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
			require.Equal(t, http.StatusAccepted, response.StatusCode)
			for _, endpoint := range []string{b.URL, a.URL} {
				response = postMCP(t, endpoint, "", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
				require.Equal(t, http.StatusOK, response.StatusCode)
				body, err = io.ReadAll(response.Body)
				require.NoError(t, err)
				require.Contains(t, string(body), `"tools":`)
				require.Empty(t, response.Header.Get("Mcp-Session-Id"))
			}
		})
	}
}

// A browser on another origin is refused unless its origin is trusted
// (MCP_ALLOWED_ORIGINS); a client that sends no Origin is not a browser.
func TestMCPRefusesForeignOrigins(t *testing.T) {
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	call := func(ts *httptest.Server, origin string) int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/mcp", strings.NewReader(list))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	ts := newTestServer(t)
	assert.Equal(t, http.StatusOK, call(ts, ""))
	assert.Equal(t, http.StatusForbidden, call(ts, "https://evil.example.com"))

	srv, err := New(Config{Addr: "127.0.0.1:0", Origins: httpx.OriginPolicy{TrustedOrigins: []string{"https://portal.example.com"}}},
		api.NewMCPServer(api.Config{}, "test"), quiet())
	require.NoError(t, err)
	trusted := httptest.NewServer(srv.Handler())
	t.Cleanup(trusted.Close)
	assert.Equal(t, http.StatusOK, call(trusted, "https://portal.example.com"))
	assert.Equal(t, http.StatusForbidden, call(trusted, "https://evil.example.com"))
}

// A proxy in the same pod that keeps the public Host reaches the loopback
// listener only when that host is allowed (MCP_ALLOWED_HOSTS).
func TestMCPAllowedHosts(t *testing.T) {
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	call := func(ts *httptest.Server) int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/mcp", strings.NewReader(list))
		require.NoError(t, err)
		req.Host = "workspace-manager.example.com"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	assert.Equal(t, http.StatusForbidden, call(newTestServer(t)), "a foreign Host on loopback")

	srv, err := New(Config{Addr: "127.0.0.1:0", Origins: httpx.OriginPolicy{AllowedHosts: []string{"workspace-manager.example.com"}}},
		api.NewMCPServer(api.Config{}, "test"), quiet())
	require.NoError(t, err)
	allowed := httptest.NewServer(srv.Handler())
	t.Cleanup(allowed.Close)
	assert.Equal(t, http.StatusOK, call(allowed))
}

// A body beyond the bound is refused, and the endpoint keeps answering.
func TestMCPBodyIsBounded(t *testing.T) {
	ts := newTestServer(t)

	big := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"pad":"` + strings.Repeat("x", maxMCPBodyBytes) + `"}}`
	resp := postMCP(t, ts.URL, "", big)
	assert.GreaterOrEqual(t, resp.StatusCode, 400)

	resp = postMCP(t, ts.URL, "", `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

// /readyz holds a starting replica back until its providers answered
// (Config.Ready); /healthz does not wait for them.
func TestReadyzWaitsForTheProviders(t *testing.T) {
	var ready atomic.Bool
	srv, err := New(Config{Addr: "127.0.0.1:0", Ready: ready.Load}, api.NewMCPServer(api.Config{}, "test"), quiet())
	require.NoError(t, err)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	status := func(path string) int {
		resp, err := http.Get(ts.URL + path) //nolint:noctx // test
		require.NoError(t, err)
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	assert.Equal(t, http.StatusServiceUnavailable, status("/readyz"))
	assert.Equal(t, http.StatusOK, status("/healthz"))
	ready.Store(true)
	assert.Equal(t, http.StatusOK, status("/readyz"))
}

// A stopping replica keeps serving for the drain, unready, so a connection
// the Service still sends it is answered, never refused; then it closes.
func TestRunDrainsBeforeShutdown(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())
	srv, err := New(Config{Addr: addr, Drain: 500 * time.Millisecond}, api.NewMCPServer(api.Config{}, "test"), quiet())
	require.NoError(t, err)
	cleanupDial := make(chan error, 1)
	srv.oauth = &oauthRuntime{log: quiet(), cleanup: func(ctx context.Context) error {
		dialer := net.Dialer{Timeout: time.Second}
		connection, err := dialer.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = connection.Close()
		}
		cleanupDial <- err
		return nil
	}}
	var accepted sync.Map
	srv.http.ConnState = func(connection net.Conn, state http.ConnState) {
		if state == http.StateNew {
			accepted.Store(connection.RemoteAddr().String(), struct{}{})
		}
	}

	ctx, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	get := func() (int, error) {
		resp, err := http.Get("http://" + addr + "/readyz") //nolint:noctx // test
		if err != nil {
			return 0, err
		}
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	}
	require.Eventually(t, func() bool { c, err := get(); return err == nil && c == http.StatusOK }, 5*time.Second, 10*time.Millisecond)
	idleConnection, err := net.DialTimeout("tcp", addr, time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = idleConnection.Close() })
	require.Eventually(t, func() bool {
		_, exists := accepted.Load(idleConnection.LocalAddr().String())
		return exists
	}, time.Second, time.Millisecond)

	stream, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/mcp", nil)
	require.NoError(t, err)
	stream.Header.Set("Accept", "text/event-stream")
	streamClient := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
	response, err := streamClient.Do(stream)
	require.NoError(t, err)
	t.Cleanup(func() { _ = response.Body.Close() })
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Contains(t, response.Header.Get("Content-Type"), "text/event-stream")
	streamDone := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, response.Body)
		streamDone <- err
	}()
	select {
	case err := <-streamDone:
		t.Fatalf("MCP stream closed before shutdown: %v", err)
	default:
	}

	stop()
	require.Eventually(t, func() bool { c, err := get(); return err == nil && c == http.StatusServiceUnavailable }, time.Second, 10*time.Millisecond,
		"the stop signal closed the listener at once instead of draining")
	select {
	case err := <-streamDone:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("MCP stream remained open during shutdown")
	}
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(httpShutdownTimeout + time.Second):
		t.Fatal("not stopped within the shutdown deadline")
	}
	require.ErrorIs(t, <-cleanupDial, syscall.ECONNREFUSED, "OAuth cleanup ran while the server could still accept requests")
	_, err = get()
	assert.Error(t, err, "still serving after the drain")
}
