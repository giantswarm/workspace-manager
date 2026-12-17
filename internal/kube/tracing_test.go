package kube

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestKubernetesRequestCreatesClientSpan(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"major":"1","minor":"34","gitVersion":"v1.34.0"}`))
	}))
	t.Cleanup(server.Close)

	path := filepath.Join(t.TempDir(), "kubeconfig")
	data := strings.Replace(kubeconfig, "https://lab.example.test:6443", server.URL, 1)
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))
	clients, err := New(Config{Kubeconfig: path})
	require.NoError(t, err)

	recorder := tracetest.NewSpanRecorder()
	tracerProvider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	ctx, parent := tracerProvider.Tracer("test").Start(t.Context(), "tool.authorize_workspace")
	defer parent.End()

	_, err = clients.Discovery.RESTClient().Get().AbsPath("/version").Do(ctx).Raw()
	require.NoError(t, err)
	spans := recorder.Ended()
	require.Len(t, spans, 1)
	require.Equal(t, trace.SpanKindClient, spans[0].SpanKind())
	require.Equal(t, parent.SpanContext().SpanID(), spans[0].Parent().SpanID())
}
