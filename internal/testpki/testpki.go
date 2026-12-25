package testpki

import (
	"crypto"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"
)

type Authority struct {
	Server tls.Certificate
	Pool   *x509.CertPool
	PEM    []byte
}

func New(t *testing.T) Authority {
	t.Helper()
	authorityKey, key := newKey(t), newKey(t)
	authority := certify(t, &x509.Certificate{IsCA: true, BasicConstraintsValid: true}, nil, authorityKey, authorityKey)
	leaf := certify(t, &x509.Certificate{
		DNSNames: []string{"localhost"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, authority, key, authorityKey)
	pool := x509.NewCertPool()
	pool.AddCert(authority)
	return Authority{
		Server: tls.Certificate{Certificate: [][]byte{leaf.Raw}, PrivateKey: key},
		Pool:   pool,
		PEM:    pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: authority.Raw}),
	}
}

func newKey(t *testing.T) crypto.Signer {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func certify(t *testing.T, template, parent *x509.Certificate, key, signer crypto.Signer) *x509.Certificate {
	t.Helper()
	template.NotBefore, template.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	if parent == nil {
		parent = template
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, key.Public(), signer)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
