package main

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	bankv1 "github.com/magntre/bank-feed-akahu/gen/magntre/bank/v1"
	"github.com/magntre/bank-feed-akahu/internal/config"
	"github.com/magntre/bank-feed-akahu/internal/feed"
	"github.com/magntre/bank-feed-akahu/internal/platform"
	"github.com/magntre/bank-feed-akahu/internal/send"
	platformv1 "github.com/magntre/core/gen/magntre/platform/v1"
	"google.golang.org/grpc"
)

type sending interface {
	Send(ctx context.Context, to send.Destination, statement feed.Statement, pulledAt time.Time) (send.Result, error)
}

type platformConnector func(ctx context.Context, core config.Core) (sender sending, disconnect func(), err error)

func connectPlatform(read fileReader, options ...grpc.DialOption) platformConnector {
	return func(ctx context.Context, core config.Core) (sending, func(), error) {
		roots, credential, err := readCore(read, core)
		if err != nil {
			return nil, nil, err
		}
		toCore, err := platform.DialCore(core.Address, roots, credential, options...)
		if err != nil {
			return nil, nil, err
		}
		registry := platformv1.NewRegistryServiceClient(toCore)
		address, err := platform.TargetAddress(ctx, registry, timer{}, send.Target)
		if err != nil {
			_ = toCore.Close()
			return nil, nil, err
		}
		toAccounting, err := platform.DialTarget(address, roots, credential, options...)
		if err != nil {
			_ = toCore.Close()
			return nil, nil, err
		}
		tokens := platform.NewMinter(platformv1.NewTokenServiceClient(toCore), platform.SystemClock{})
		sender := send.NewSender(bankv1.NewBankServiceClient(toAccounting), tokens, timer{})
		return sender, func() {
			_ = toAccounting.Close()
			_ = toCore.Close()
		}, nil
	}
}

func readCore(read fileReader, core config.Core) (*x509.CertPool, platform.Credential, error) {
	authorities, err := read(core.CAFile)
	if err != nil {
		return nil, platform.Credential{}, fmt.Errorf("the certificate authority of the platform cannot be read: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(authorities) {
		return nil, platform.Credential{}, errors.New("the file of the platform's certificate authority holds no certificate")
	}
	secret, err := read(core.SecretFile)
	if err != nil {
		var pathError *fs.PathError
		if errors.As(err, &pathError) {
			err = pathError.Err
		}
		return nil, platform.Credential{}, fmt.Errorf("the file of the core secret cannot be read: %w", err)
	}
	credential, err := platform.WithSecret(strings.TrimSpace(string(secret)))
	return roots, credential, err
}
