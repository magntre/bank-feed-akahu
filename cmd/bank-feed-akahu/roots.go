package main

import (
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
)

const providerRootsFile = "/etc/ssl/certs/ca-certificates.crt"

func readRoots(read fileReader) (*x509.CertPool, error) {
	data, err := read(providerRootsFile)
	if err != nil {
		var pathError *fs.PathError
		if errors.As(err, &pathError) {
			err = pathError.Err
		}
		return nil, fmt.Errorf("the certificate authorities at %s cannot be read: %w", providerRootsFile, err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		return nil, fmt.Errorf("the file of certificate authorities at %s holds no certificate", providerRootsFile)
	}
	return roots, nil
}
