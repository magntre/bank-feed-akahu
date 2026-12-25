package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/config"
	"github.com/magntre/bank-feed-akahu/internal/fakeprovider"
)

const host = "api.akahu.io"

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: fake-provider <folder for the files the program is given>")
	}
	log.Fatal(serve(os.Args[1]))
}

func serve(folder string) error {
	authorityPEM, certificate, err := certificates(time.Now())
	if err != nil {
		return err
	}
	configuration, err := json.Marshal(config.Config{
		TimeZone: "Pacific/Auckland",
		Connections: []config.Connection{{
			Name: "invented", Tenant: "invented-tenant", AppTokenFile: "app.token", UserTokenFile: "user.token",
			Accounts: []config.Account{
				{AkahuID: fakeprovider.Account, BankAccountID: "invented-everyday"},
				{AkahuID: fakeprovider.ForeignAccount, BankAccountID: "invented-travel"},
			},
		}},
	})
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", ":443")
	if err != nil {
		return err
	}
	app, user := rand.Text(), rand.Text()
	for name, content := range map[string][]byte{
		"ca-certificates.crt": authorityPEM,
		"config.json":         configuration,
		"app.token":           []byte(app),
		"user.token":          []byte(user),
	} {
		if err := os.WriteFile(filepath.Join(folder, name), content, 0o644); err != nil {
			return err
		}
	}
	fmt.Println("ready")
	server := &http.Server{
		Handler:           fakeprovider.New(time.Now, app, user),
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{certificate}},
	}
	return server.ServeTLS(listener, "", "")
}

func certificates(now time.Time) ([]byte, tls.Certificate, error) {
	authorityKey, authorityKeyError := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	serverKey, serverKeyError := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err := errors.Join(authorityKeyError, serverKeyError); err != nil {
		return nil, tls.Certificate{}, err
	}
	authority := &x509.Certificate{
		Subject:   pkix.Name{CommonName: "invented authority"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	authorityDER, err := x509.CreateCertificate(rand.Reader, authority, authority, &authorityKey.PublicKey, authorityKey)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	server := &x509.Certificate{
		DNSNames:  []string{host},
		NotBefore: authority.NotBefore, NotAfter: authority.NotAfter,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature,
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, server, authority, &serverKey.PublicKey, authorityKey)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	authorityPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: authorityDER})
	return authorityPEM, tls.Certificate{Certificate: [][]byte{serverDER}, PrivateKey: serverKey}, nil
}
