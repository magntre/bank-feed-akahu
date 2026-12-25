package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
)

func authority(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestRunStopsWithoutCertificateAuthorities(t *testing.T) {
	cases := map[string]struct {
		contents map[string]string
		want     string
	}{
		"no file":        {map[string]string{}, "cannot be read"},
		"no certificate": {map[string]string{providerRootsFile: "nothing"}, "holds no certificate"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			test.contents["config.json"] = configuration
			var out, errors strings.Builder
			connected := false
			connect := func(*x509.CertPool) bankSource {
				connected = true
				return sourceFunc(func(akahu.Tokens) ([]akahu.Account, error) { return nil, nil })
			}

			code := run(t.Context(), []string{"accounts", "config.json"},
				commands{connect: connect, read: files(test.contents), out: &out, errors: &errors})

			if code != exitUsage || connected || !strings.Contains(errors.String(), test.want) ||
				!strings.Contains(errors.String(), "/etc/ssl/certs/ca-certificates.crt") {
				t.Errorf("code %d, connected %t, errors %q", code, connected, errors.String())
			}
		})
	}
}

func TestRunConnectsWithTheAuthoritiesOfTheFile(t *testing.T) {
	ca := authority(t)
	want := x509.NewCertPool()
	want.AppendCertsFromPEM([]byte(ca))
	var out, errors strings.Builder
	var got *x509.CertPool
	connect := func(roots *x509.CertPool) bankSource {
		got = roots
		return sourceFunc(func(akahu.Tokens) ([]akahu.Account, error) { return nil, nil })
	}
	contents := map[string]string{providerRootsFile: ca, "config.json": configuration}

	run(t.Context(), []string{"accounts", "config.json"},
		commands{connect: connect, read: files(contents), out: &out, errors: &errors})

	if !want.Equal(got) {
		t.Errorf("connected with %v, errors %q", got, errors.String())
	}
}
