package main

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
	"github.com/magntre/bank-feed-akahu/internal/config"
	"github.com/magntre/bank-feed-akahu/internal/feed"
)

type bankSource interface {
	Accounts(context.Context, akahu.Tokens) ([]akahu.Account, error)
	feed.Source
}

type commands struct {
	platform platformConnector
	wait     func(context.Context, time.Duration) error
	connect  func(*x509.CertPool) bankSource
	client   bankSource
	read     fileReader
	now      func() time.Time
	out      io.Writer
	errors   io.Writer
}

type visit func(connection config.Connection, tokens akahu.Tokens, listed []akahu.Account) (usable bool)

func (c commands) accounts(ctx context.Context, settings config.Config) int {
	anywhere := configuredAnywhere(settings)
	return c.eachConnection(ctx, settings, func(connection config.Connection, _ akahu.Tokens, listed []akahu.Account) bool {
		return c.print(connection, listed, anywhere)
	})
}

func configuredAnywhere(settings config.Config) map[string]bool {
	anywhere := map[string]bool{}
	for _, connection := range settings.Connections {
		for _, account := range connection.Accounts {
			anywhere[account.AkahuID] = true
		}
	}
	return anywhere
}

func (c commands) eachConnection(ctx context.Context, settings config.Config, use visit) int {
	code := 0
	for _, connection := range settings.Connections {
		if ctx.Err() != nil {
			fmt.Fprintf(c.errors, "connection %q, tenant %q: not tried, the run has ended\n", connection.Name, connection.Tenant)
			code = exitFailed
			continue
		}
		tokens, listed, err := c.accountsOf(ctx, connection)
		if err != nil {
			fmt.Fprintf(c.errors, "connection %q, tenant %q: %v\n", connection.Name, connection.Tenant, err)
			code = exitFailed
			continue
		}
		if !use(connection, tokens, listed) {
			code = exitFailed
		}
	}
	return code
}

func (c commands) accountsOf(ctx context.Context, connection config.Connection) (akahu.Tokens, []akahu.Account, error) {
	tokens, err := readTokens(c.read, connection)
	if err != nil {
		return akahu.Tokens{}, nil, err
	}
	listed, err := c.client.Accounts(ctx, tokens)
	return tokens, listed, err
}

func (c commands) print(connection config.Connection, accounts []akahu.Account, anywhere map[string]bool) (usable bool) {
	fmt.Fprintf(c.out, "connection %q, tenant %q\n", connection.Name, connection.Tenant)
	configured := map[string]config.Account{}
	for _, account := range connection.Accounts {
		configured[account.AkahuID] = account
	}
	isListed := map[string]bool{}
	for _, account := range accounts {
		isListed[account.ID] = true
	}
	oneTarget := true
	for _, account := range accounts {
		fmt.Fprintf(c.out, "  %s  %s  %s  %s  %s  %q", account.ID, printable(account.Type),
			printable(account.Balance.Currency), printable(account.Status), printable(account.Number), account.Name)
		if target, found := configured[account.ID]; found {
			fmt.Fprintf(c.out, "  -> bank account %q", target.BankAccountID)
			delete(configured, account.ID)
		}
		if target, found := configured[account.EarlierID]; found && !isListed[account.EarlierID] {
			fmt.Fprintf(c.out, "  -> bank account %q, configured by its earlier id %s", target.BankAccountID, target.AkahuID)
			delete(configured, account.EarlierID)
		}
		fmt.Fprintln(c.out)
		if anywhere[account.ID] && anywhere[account.EarlierID] {
			fmt.Fprintf(c.out, "  %s and %s are one account and both are configured: remove one\n", account.ID, account.EarlierID)
			oneTarget = false
		}
	}
	for _, account := range connection.Accounts {
		if _, unlisted := configured[account.AkahuID]; unlisted {
			fmt.Fprintf(c.out, "  %s is configured and the service does not list it\n", account.AkahuID)
		}
	}
	return oneTarget && len(configured) == 0
}

func printable(value string) string {
	if value == "" {
		return "-"
	}
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, value)
}
