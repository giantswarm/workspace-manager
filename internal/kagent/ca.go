package kagent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"

	"google.golang.org/grpc/credentials"
)

// reloadingCA is TLS that trusts only the CA bundle in file, read anew per
// handshake since a projected trust bundle rotates in place.
type reloadingCA struct {
	credentials.TransportCredentials
	file string
}

func (c *reloadingCA) ClientHandshake(ctx context.Context, authority string, conn net.Conn) (net.Conn, credentials.AuthInfo, error) {
	creds, err := caCredentials(c.file)
	if err != nil {
		return nil, nil, err
	}
	return creds.ClientHandshake(ctx, authority, conn)
}

func (c *reloadingCA) Clone() credentials.TransportCredentials {
	return &reloadingCA{TransportCredentials: c.TransportCredentials.Clone(), file: c.file}
}

func caCredentials(file string) (credentials.TransportCredentials, error) {
	pem, err := os.ReadFile(file) //nolint:gosec // the CA path is the operator's own flag
	if err != nil {
		return nil, fmt.Errorf("kagent CA file: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("kagent CA file %s holds no PEM certificate", file)
	}
	return credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}), nil
}
