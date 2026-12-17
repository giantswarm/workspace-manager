package kube

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/giantswarm/mcp-toolkit/k8s"
	"k8s.io/client-go/util/flowcontrol"
)

// Config selects how to reach the API server.
type Config struct {
	// Kubeconfig is an explicit kubeconfig path; empty uses the default
	// loading rules ($KUBECONFIG, ~/.kube/config).
	Kubeconfig string
	// Context overrides the kubeconfig's current context.
	Context string
	// InCluster forces in-cluster auth. When false and no kubeconfig is
	// found, in-cluster auth is still tried if the pod environment is present.
	InCluster bool
	// QPS and Burst bound the requests to the API server, every client of the
	// process together: the controller, the sign-ins and the tools a person
	// waits on draw from one budget. Zero is DefaultQPS and DefaultBurst.
	QPS   float32
	Burst int
	// Logger records a request that waited for the budget; nil is
	// slog.Default.
	Logger *slog.Logger
}

// DefaultQPS and DefaultBurst size the budget for a server that answers
// people while its controller syncs: client-go's own 5 and 10 hold a tool
// call behind a running sync cycle's requests for a second. The API server's
// priority and fairness protects it beyond that.
const (
	DefaultQPS   = 50
	DefaultBurst = 100
)

// New builds the clients.
func New(cfg Config) (*k8s.Clients, error) {
	if cfg.QPS < 0 || cfg.Burst < 0 {
		return nil, fmt.Errorf("kubernetes client budget: QPS and burst must not be negative, got %g and %d", cfg.QPS, cfg.Burst)
	}
	restCfg, err := k8s.LoadRESTConfig(k8s.RESTConfigOptions{KubeconfigPath: cfg.Kubeconfig, ContextName: cfg.Context, InCluster: cfg.InCluster})
	if err != nil {
		return nil, err
	}
	restCfg.UserAgent = "workspace-manager"
	restCfg.RateLimiter = newRateLimiter(cfg)
	return k8s.NewClients(restCfg)
}

// throttledAfter is the wait for the budget worth a log line: client-go's own
// threshold for its throttling message.
const throttledAfter = 50 * time.Millisecond

// loggedLimiter is the process's token bucket, logging every request that
// waited for it.
type loggedLimiter struct {
	flowcontrol.RateLimiter
	log *slog.Logger
}

func newRateLimiter(cfg Config) flowcontrol.RateLimiter {
	qps, burst := cfg.QPS, cfg.Burst
	if qps == 0 {
		qps = DefaultQPS
	}
	if burst == 0 {
		burst = DefaultBurst
	}
	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	return &loggedLimiter{RateLimiter: flowcontrol.NewTokenBucketRateLimiter(qps, burst), log: log}
}

// Wait implements flowcontrol.RateLimiter, the call every request makes.
func (l *loggedLimiter) Wait(ctx context.Context) error {
	start := time.Now()
	err := l.RateLimiter.Wait(ctx)
	if waited := time.Since(start); waited >= throttledAfter {
		l.log.DebugContext(ctx, "kubernetes request waited for the client's budget", "waited", waited, "qps", l.QPS())
	}
	return err
}
