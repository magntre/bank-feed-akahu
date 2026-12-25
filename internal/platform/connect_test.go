package platform

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"
	"go/parser"
	"go/token"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	platformv1 "github.com/magntre/core/gen/magntre/platform/v1"
	"github.com/magntre/core/tlsprofile"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/test/bufconn"
)

type authority struct {
	certificate *x509.Certificate
	key         crypto.Signer
	pool        *x509.CertPool
}

func newKey(t *testing.T) crypto.Signer {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func certify(t *testing.T, template *x509.Certificate, issuer *authority, key crypto.Signer) *x509.Certificate {
	t.Helper()
	template.NotBefore, template.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	parent, signer := template, key
	if issuer != nil {
		parent, signer = issuer.certificate, issuer.key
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

func newAuthority(t *testing.T) *authority {
	t.Helper()
	key := newKey(t)
	certificate := certify(t, &x509.Certificate{
		Subject: pkix.Name{CommonName: "test authority"}, IsCA: true, BasicConstraintsValid: true,
	}, nil, key)
	pool := x509.NewCertPool()
	pool.AddCert(certificate)
	return &authority{certificate, key, pool}
}

func (a *authority) issue(t *testing.T, key crypto.Signer, usage ...x509.ExtKeyUsage) tls.Certificate {
	t.Helper()
	leaf := certify(t, &x509.Certificate{DNSNames: []string{"localhost"}, ExtKeyUsage: usage}, a, key)
	return tls.Certificate{Certificate: [][]byte{leaf.Raw}, PrivateKey: key}
}

func serverSettings(t *testing.T, ca *authority) *tls.Config {
	t.Helper()
	settings, err := tlsprofile.Server(ca.issue(t, newKey(t), x509.ExtKeyUsageServerAuth), ca.pool)
	if err != nil {
		t.Fatal(err)
	}
	return settings
}

func presenting(settings *tls.Config, certificate tls.Certificate) *tls.Config {
	changed := settings.Clone()
	changed.Certificates = []tls.Certificate{certificate}
	return changed
}

func handshake(t *testing.T, client, server *tls.Config) error {
	t.Helper()
	listener := bufconn.Listen(1 << 16)
	defer listener.Close()
	go func() {
		accepted, err := listener.Accept()
		if err != nil {
			return
		}
		defer accepted.Close()
		connection := tls.Server(accepted, server)
		if connection.HandshakeContext(t.Context()) == nil {
			_, _ = connection.Read(make([]byte, 1))
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	near, err := listener.DialContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer near.Close()
	return tls.Client(near, client).HandshakeContext(ctx)
}

func TestTheClientKeepsThePlatformsTLSRules(t *testing.T) {
	ca := newAuthority(t)
	good := serverSettings(t, ca)
	smallKey, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	classical := good.Clone()
	classical.CurvePreferences = []tls.CurveID{tls.X25519}
	older := good.Clone()
	older.MaxVersion = tls.VersionTLS12

	cases := map[string]struct {
		server  *tls.Config
		roots   *x509.CertPool
		name    string
		refusal string
	}{
		"as the rules say":       {good, ca.pool, "localhost", ""},
		"another authority":      {good, newAuthority(t).pool, "localhost", "unknown authority"},
		"another name":           {good, ca.pool, "other.invalid", "not other.invalid"},
		"a classical group":      {classical, ca.pool, "localhost", "handshake failure"},
		"an older version":       {older, ca.pool, "localhost", "protocol version"},
		"a smaller key":          {presenting(good, ca.issue(t, smallKey, x509.ExtKeyUsageServerAuth)), ca.pool, "localhost", "not ML-DSA-87"},
		"a caller's certificate": {presenting(good, ca.issue(t, newKey(t), x509.ExtKeyUsageClientAuth)), ca.pool, "localhost", "incompatible key usage"},
		"two usages": {presenting(good, ca.issue(t, newKey(t), x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth)),
			ca.pool, "localhost", "server authentication only"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			client, err := tlsConfig(test.roots, test.name, nil)
			if err != nil {
				t.Fatal(err)
			}

			err = handshake(t, client, test.server)

			if (err == nil) != (test.refusal == "") || (err != nil && !strings.Contains(err.Error(), test.refusal)) {
				t.Errorf("error %v", err)
			}
		})
	}
}

func TestAnotherSuiteOrGroupIsRefused(t *testing.T) {
	for name, state := range map[string]tls.ConnectionState{
		"suite": {CipherSuite: tls.TLS_AES_128_GCM_SHA256, CurveID: tls.MLKEM1024},
		"group": {CipherSuite: tls.TLS_AES_256_GCM_SHA384, CurveID: tls.X25519},
	} {
		err := verifyServer(state)

		if err == nil || !strings.Contains(err.Error(), "TLS_AES_256_GCM_SHA384 with MLKEM1024") {
			t.Errorf("another %s: error %v", name, err)
		}
	}
}

func TestWhatAServersChainMustBe(t *testing.T) {
	strong, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	weak, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	signed := func(change func(*x509.Certificate)) *x509.Certificate {
		certificate := &x509.Certificate{PublicKey: strong.PublicKey(), SignatureAlgorithm: x509.MLDSA87,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		change(certificate)
		return certificate
	}
	leaf := signed(func(*x509.Certificate) {})

	for name, chain := range map[string][]*x509.Certificate{
		"no certificate":       nil,
		"a smaller ML-DSA key": {signed(func(c *x509.Certificate) { c.PublicKey = weak.PublicKey() })},
		"another signature":    {signed(func(c *x509.Certificate) { c.SignatureAlgorithm = x509.MLDSA65 })},
		"a weaker authority":   {leaf, signed(func(c *x509.Certificate) { c.PublicKey = weak.PublicKey() })},
		"a CA as the server":   {signed(func(c *x509.Certificate) { c.IsCA = true })},
		"an unknown usage":     {signed(func(c *x509.Certificate) { c.UnknownExtKeyUsage = []asn1.ObjectIdentifier{{1, 2, 3}} })},
	} {
		if checkServerChain(chain) == nil {
			t.Errorf("%s is accepted", name)
		}
	}
	if err := checkServerChain([]*x509.Certificate{leaf}); err != nil {
		t.Error(err)
	}
}

type recorder struct {
	platformv1.UnimplementedTokenServiceServer
	authorization []string
	certificates  int
}

func (r *recorder) Mint(ctx context.Context, _ *platformv1.MintRequest) (*platformv1.MintResponse, error) {
	sent, _ := metadata.FromIncomingContext(ctx)
	r.authorization = sent.Get("authorization")
	return &platformv1.MintResponse{Token: "minted", ExpiresIn: 60}, nil
}

func TestWhatEachConnectionPresents(t *testing.T) {
	ca := newAuthority(t)
	secret, err := WithSecret(strings.Repeat("s", secretLength))
	if err != nil {
		t.Fatal(err)
	}
	certificate := WithCertificate(ca.issue(t, newKey(t), x509.ExtKeyUsageClientAuth))

	type dialer func(string, *x509.CertPool, Credential, ...grpc.DialOption) (*grpc.ClientConn, error)
	cases := map[string]struct {
		dial          dialer
		credential    Credential
		options       []grpc.CallOption
		authorization []string
		certificates  int
	}{
		"core with a secret":      {DialCore, secret, nil, []string{"Secret " + strings.Repeat("s", secretLength)}, 0},
		"core with a certificate": {DialCore, certificate, nil, nil, 1},
		"target for a caller with a secret": {DialTarget, secret,
			[]grpc.CallOption{Bearer(Token{new("minted")})}, []string{"Bearer minted"}, 0},
		"target for a caller with a certificate": {DialTarget, certificate,
			[]grpc.CallOption{Bearer(Token{new("minted")})}, []string{"Bearer minted"}, 1},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			listener := bufconn.Listen(1 << 16)
			service := &recorder{}
			settings := serverSettings(t, ca)
			verify := settings.VerifyConnection
			settings.VerifyConnection = func(connection tls.ConnectionState) error {
				service.certificates = len(connection.PeerCertificates)
				return verify(connection)
			}
			server := grpc.NewServer(grpc.Creds(credentials.NewTLS(settings)))
			platformv1.RegisterTokenServiceServer(server, service)
			go func() { _ = server.Serve(listener) }()
			defer server.Stop()
			connection, err := test.dial("localhost:443", ca.pool, test.credential,
				grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
				grpc.WithNoProxy())
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			_, err = platformv1.NewTokenServiceClient(connection).Mint(ctx, &platformv1.MintRequest{}, test.options...)

			if err != nil || !slices.Equal(service.authorization, test.authorization) || service.certificates != test.certificates {
				t.Errorf("authorization %q, %d certificates, error %v", service.authorization, service.certificates, err)
			}
		})
	}
}

func TestDialRefuses(t *testing.T) {
	ca := newAuthority(t)
	secret, err := WithSecret(strings.Repeat("s", secretLength))
	if err != nil {
		t.Fatal(err)
	}
	for name, dialled := range map[string]func() (*grpc.ClientConn, error){
		"no credential for the core": func() (*grpc.ClientConn, error) { return DialCore("localhost:443", ca.pool, Credential{}) },
		"no port":                    func() (*grpc.ClientConn, error) { return DialCore("localhost", ca.pool, secret) },
		"no authority":               func() (*grpc.ClientConn, error) { return DialTarget("localhost:443", nil, secret) },
	} {
		if _, err := dialled(); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
	for _, value := range []string{"", "short", strings.Repeat("s", 42) + " ", strings.Repeat("s", 44)} {
		if _, err := WithSecret(value); err == nil {
			t.Errorf("%q is taken as a secret", value)
		}
	}
}

func TestSecretsAndTokensDoNotShow(t *testing.T) {
	secret, err := WithSecret("marker" + strings.Repeat("s", secretLength-6))
	if err != nil {
		t.Fatal(err)
	}
	made := Token{new("minted")}

	holder := struct {
		credential Credential
		token      Token
	}{secret, made}

	shown := fmt.Sprintf("%v %+v %#v %s %q %v %v", secret, secret, &secret, made, made, []Credential{secret}, []Token{made})
	held := fmt.Sprintf("%v %+v %#v %+v", holder, holder, holder, &holder)

	if strings.Contains(shown+held, "marker") || strings.Contains(shown+held, "minted") {
		t.Errorf("shown: %s", shown)
	}
}

func TestThePackageImportsOnlyGoAndThePlatform(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("files %v, error %v", files, err)
	}
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imported := range parsed.Imports {
			path, err := strconv.Unquote(imported.Path.Value)
			domain, _, _ := strings.Cut(path, "/")
			platform := strings.HasPrefix(path, "github.com/magntre/core/") || domain == "google.golang.org"
			if err != nil || (strings.Contains(domain, ".") && !platform) {
				t.Errorf("%s imports %s", file, path)
			}
		}
	}
}
