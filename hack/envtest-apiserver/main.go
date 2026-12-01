// Command envtest-apiserver runs envtest's kube-apiserver and etcd with the
// Workspace CRD installed and writes an admin kubeconfig, so that `serve` can
// start outside a cluster, as the MCP conformance workflow runs it. It needs
// KUBEBUILDER_ASSETS (make test-envtest shows how to set it) and stops on
// SIGINT or SIGTERM.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

func main() {
	crds := flag.String("crds", "helm/workspace-manager/files/crds", "Directory of the CRDs to install")
	kubeconfig := flag.String("write-kubeconfig", "", "Path the admin kubeconfig is written to")
	flag.Parse()
	if err := run(*crds, *kubeconfig); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(crds, kubeconfig string) error {
	if kubeconfig == "" {
		return fmt.Errorf("--write-kubeconfig is required")
	}
	env := &envtest.Environment{CRDDirectoryPaths: []string{crds}, ErrorIfCRDPathMissing: true}
	if _, err := env.Start(); err != nil {
		return fmt.Errorf("start envtest: %w", err)
	}
	defer func() { _ = env.Stop() }()
	if err := os.WriteFile(kubeconfig, env.KubeConfig, 0o600); err != nil {
		return fmt.Errorf("write kubeconfig: %w", err)
	}
	fmt.Println("envtest API server ready, kubeconfig at", kubeconfig)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	return nil
}
