package platform

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

const secretLength = 43

type Credential struct {
	certificate *tls.Certificate
	secret      *string
}

func WithCertificate(certificate tls.Certificate) Credential {
	return Credential{certificate: &certificate}
}

func WithSecret(secret string) (Credential, error) {
	outside := func(r rune) bool { return r <= ' ' || r > '~' }
	if len(secret) != secretLength || strings.ContainsFunc(secret, outside) {
		return Credential{}, errors.New("platform: a secret is 43 printable ASCII characters")
	}
	return Credential{secret: &secret}, nil
}

func (Credential) Format(state fmt.State, _ rune) {
	_, _ = state.Write([]byte("credential(redacted)"))
}

func DialCore(address string, roots *x509.CertPool, credential Credential, options ...grpc.DialOption) (*grpc.ClientConn, error) {
	if credential.secret != nil {
		options = append(options, grpc.WithPerRPCCredentials(authorization("Secret "+*credential.secret)))
	} else if credential.certificate == nil {
		return nil, errors.New("platform: the core needs a certificate or a secret")
	}
	return dial(address, roots, credential.certificate, options)
}

func DialTarget(address string, roots *x509.CertPool, caller Credential, options ...grpc.DialOption) (*grpc.ClientConn, error) {
	return dial(address, roots, caller.certificate, options)
}

func Bearer(token Token) grpc.CallOption {
	return grpc.PerRPCCredentials(authorization("Bearer " + *token.value))
}

func dial(address string, roots *x509.CertPool, certificate *tls.Certificate, options []grpc.DialOption) (*grpc.ClientConn, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("platform: the address %q is not a host and a port", address)
	}
	settings, err := tlsConfig(roots, host, certificate)
	if err != nil {
		return nil, err
	}
	options = append(options, grpc.WithTransportCredentials(credentials.NewTLS(settings)))
	return grpc.NewClient(address, options...)
}

type authorization string

func (a authorization) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": string(a)}, nil
}

func (authorization) RequireTransportSecurity() bool { return true }
