package platform

import (
	"crypto/mldsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"slices"
)

func tlsConfig(roots *x509.CertPool, serverName string, certificate *tls.Certificate) (*tls.Config, error) {
	if roots == nil || serverName == "" {
		return nil, errors.New("platform: a connection needs the CA of the server and its name")
	}
	settings := &tls.Config{
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.MLKEM1024},
		RootCAs:          roots,
		ServerName:       serverName,
		VerifyConnection: verifyServer,
	}
	if certificate != nil {
		settings.Certificates = []tls.Certificate{*certificate}
	}
	return settings, nil
}

func verifyServer(connection tls.ConnectionState) error {
	if connection.CipherSuite != tls.TLS_AES_256_GCM_SHA384 || connection.CurveID != tls.MLKEM1024 {
		return fmt.Errorf("platform: %s is not on TLS_AES_256_GCM_SHA384 with MLKEM1024", connection.ServerName)
	}
	refused := errors.New("the server sent no certificate")
	for _, chain := range connection.VerifiedChains {
		if refused = checkServerChain(chain); refused == nil {
			return nil
		}
	}
	return fmt.Errorf("platform: %s: %w", connection.ServerName, refused)
}

func checkServerChain(chain []*x509.Certificate) error {
	if len(chain) == 0 {
		return errors.New("the server sent no certificate")
	}
	for _, certificate := range chain {
		key, ok := certificate.PublicKey.(*mldsa.PublicKey)
		if !ok || key.Parameters() != mldsa.MLDSA87() || certificate.SignatureAlgorithm != x509.MLDSA87 {
			return errors.New("a certificate of the server's chain is not ML-DSA-87")
		}
	}
	leaf := chain[0]
	if leaf.IsCA || len(leaf.UnknownExtKeyUsage) > 0 ||
		!slices.Equal(leaf.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}) {
		return errors.New("the server's certificate is not one for server authentication only")
	}
	return nil
}
