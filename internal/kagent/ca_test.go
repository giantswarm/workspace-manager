package kagent_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/workspace-manager/internal/kagent"
	"github.com/giantswarm/workspace-manager/internal/kagent/kagenttest"
)

const (
	waitForRedial = 10 * time.Second
	redialPoll    = 50 * time.Millisecond
)

// otherCA is a CA that signed nothing here.
func otherCA(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// certificate is a self-signed serving certificate for 127.0.0.1 and its PEM.
func certificate(t *testing.T) (tls.Certificate, []byte) {
	t.Helper()
	srv := httptest.NewTLSServer(nil)
	defer srv.Close()
	cert := srv.TLS.Certificates[0]
	return cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
}

func TestSessionsOverTLSTrustsTheCAFile(t *testing.T) {
	cert, ca := certificate(t)
	srv := kagenttest.NewTLS(t, cert)
	srv.Put(kagent.Session{ID: "a"})
	file := filepath.Join(t.TempDir(), "ca.crt")
	require.NoError(t, os.WriteFile(file, otherCA(t), 0o600))

	c, err := kagent.Dial(srv.Target, "", file)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	_, err = c.Sessions(t.Context())
	require.ErrorContains(t, err, "certificate signed by unknown authority")

	// The bundle is read per handshake: a rotated one is trusted without a
	// restart.
	require.NoError(t, os.WriteFile(file, ca, 0o600))
	require.Eventually(t, func() bool {
		got, err := c.Sessions(t.Context())
		return err == nil && len(got) == 1
	}, waitForRedial, redialPoll)

	system, err := kagent.Dial(srv.Target, "", "")
	require.NoError(t, err)
	t.Cleanup(func() { _ = system.Close() })
	_, err = system.Sessions(t.Context())
	require.ErrorContains(t, err, "certificate signed by unknown authority", "the system's roots do not know it")
}

func TestDialRefusesAnUnusableCAFile(t *testing.T) {
	junk := filepath.Join(t.TempDir(), "ca.crt")
	require.NoError(t, os.WriteFile(junk, []byte("not a certificate"), 0o600))
	for name, tc := range map[string]struct{ target, file, err string }{
		"absent":    {"grpcs://kagent:8444", "/nonexistent/ca.crt", "kagent CA file"},
		"not PEM":   {"grpcs://kagent:8444", junk, "holds no PEM certificate"},
		"plaintext": {"grpc://kagent:8083", junk, "a CA file needs grpcs://"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := kagent.Dial(tc.target, "", tc.file)
			require.ErrorContains(t, err, tc.err)
		})
	}
}
