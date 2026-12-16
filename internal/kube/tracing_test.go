package kube

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"k8s.io/client-go/rest"
)

func TestKubernetesRequestCreatesClientSpan(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"major":"1","minor":"34","gitVersion":"v1.34.0"}`))
	}))
	t.Cleanup(server.Close)

	config := &rest.Config{Host: server.URL}
	clients, err := fromRESTConfig(config)
	require.NoError(t, err)
	require.Nil(t, config.WrapTransport)

	recorder := tracetest.NewSpanRecorder()
	tracerProvider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	ctx, parent := tracerProvider.Tracer("test").Start(t.Context(), "tool.authorize_workspace")
	defer parent.End()

	_, err = clients.Typed().Discovery().RESTClient().Get().AbsPath("/version").Do(ctx).Raw()
	require.NoError(t, err)
	spans := recorder.Ended()
	require.Len(t, spans, 1)
	require.Equal(t, trace.SpanKindClient, spans[0].SpanKind())
	require.Equal(t, parent.SpanContext().SpanID(), spans[0].Parent().SpanID())
}
