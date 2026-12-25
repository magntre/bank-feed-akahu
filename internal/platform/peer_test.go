package platform

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAServerOnAnotherTLSLibraryIsStillOutOfReach(t *testing.T) {
	address, shared := os.Getenv("PEER_ADDRESS"), os.Getenv("PEER_SHARED")
	if address == "" {
		t.Skip("scripts/handshake.sh runs this beside the server")
	}
	ca := newAuthority(t)
	server := ca.issue(t, newKey(t), x509.ExtKeyUsageServerAuth)
	key, err := x509.MarshalPKCS8PrivateKey(server.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	writePEM(t, shared, "server.key", "PRIVATE KEY", key)
	writePEM(t, shared, "server.pem", "CERTIFICATE", server.Certificate[0])
	writePEM(t, shared, "ca.pem", "CERTIFICATE", ca.certificate.Raw)
	settings, err := tlsConfig(ca.pool, "localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	err = dialOnceListening(t, address, settings)

	if err == nil {
		t.Fatal("this Go release completes the handshake with that server: " +
			"accounting can now be reached (ADR 0001), so turn this test into one that expects success")
	}
	if !strings.HasSuffix(err.Error(), "remote error: tls: handshake failure") {
		t.Fatalf("the handshake failed for another reason than the known one: %v", err)
	}
}

func dialOnceListening(t *testing.T, address string, settings *tls.Config) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for {
		raw, err := new(net.Dialer).DialContext(ctx, "tcp", address)
		if err == nil {
			defer raw.Close()
			return tls.Client(raw, settings).HandshakeContext(ctx)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no server at %s: %v", address, err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func writePEM(t *testing.T, directory, name, kind string, der []byte) {
	t.Helper()
	partial := filepath.Join(directory, name+".part")
	if err := os.WriteFile(partial, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(partial, filepath.Join(directory, name)); err != nil {
		t.Fatal(err)
	}
}
