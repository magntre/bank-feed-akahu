package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
	"github.com/magntre/bank-feed-akahu/internal/config"
	"github.com/magntre/bank-feed-akahu/internal/feed"
)

const (
	currency   = "NZD"
	shownLines = 5
)

func (c commands) check(ctx context.Context, settings config.Config) int {
	return c.eachAccount(ctx, settings, func(config.Account) int { return settings.Days },
		func(_ context.Context, _ config.Connection, _ config.Account, statement feed.Statement, _ time.Time) error {
			c.show(statement)
			return nil
		})
}

type handling func(ctx context.Context, connection config.Connection, account config.Account, statement feed.Statement, read time.Time) error

func (c commands) eachAccount(ctx context.Context, settings config.Config, days func(config.Account) int, handle handling) int {
	anywhere := configuredAnywhere(settings)
	return c.eachConnection(ctx, settings, func(connection config.Connection, tokens akahu.Tokens, listed []akahu.Account) bool {
		fmt.Fprintf(c.out, "connection %q, tenant %q\n", connection.Name, connection.Tenant)
		if len(connection.Accounts) == 0 {
			fmt.Fprintln(c.out, "  no account is configured")
		}
		usable := true
		for position, configured := range connection.Accounts {
			fmt.Fprintf(c.out, "  %s -> bank account %q\n", configured.AkahuID, configured.BankAccountID)
			account, err := pick(configured, listed, anywhere)
			if err == nil && account.Balance.Currency != currency {
				fmt.Fprintf(c.out, "    skipped: only %s accounts are read\n", currency)
				continue
			}
			if err == nil {
				window := feed.Window{Now: c.now(), Zone: settings.Zone, Days: days(configured)}
				err = c.oneAccount(ctx, tokens, account, window, func(ctx context.Context, statement feed.Statement) error {
					return handle(ctx, connection, configured, statement, window.Now)
				})
			}
			if err != nil {
				fmt.Fprintf(c.errors, "connection %q, tenant %q, account %s: %v\n",
					connection.Name, connection.Tenant, configured.AkahuID, err)
				usable = false
				if errors.Is(err, akahu.ErrReconnect) {
					c.reportNotTried(connection, connection.Accounts[position+1:])
					return false
				}
			}
		}
		return usable
	})
}

func (c commands) reportNotTried(connection config.Connection, accounts []config.Account) {
	for _, account := range accounts {
		fmt.Fprintf(c.errors, "connection %q, tenant %q, account %s: not tried, the tokens are refused\n",
			connection.Name, connection.Tenant, account.AkahuID)
	}
}

func pick(configured config.Account, listed []akahu.Account, anywhere map[string]bool) (akahu.Account, error) {
	position := slices.IndexFunc(listed, func(account akahu.Account) bool { return account.ID == configured.AkahuID })
	if position < 0 {
		position = slices.IndexFunc(listed, func(account akahu.Account) bool { return account.EarlierID == configured.AkahuID })
	}
	if position < 0 {
		return akahu.Account{}, errors.New("the service does not list it")
	}
	account := listed[position]
	if anywhere[account.ID] && anywhere[account.EarlierID] {
		return akahu.Account{}, fmt.Errorf("%s and %s are one account and both are configured: remove one",
			account.ID, account.EarlierID)
	}
	return account, nil
}

func (c commands) show(statement feed.Statement) {
	balance := "not given"
	if statement.Balance != nil {
		balance = statement.Balance.String() + " " + currency
	}
	fmt.Fprintf(c.out, "    %s to %s: %d settled, %d pending, balance %s\n",
		statement.From, statement.To, len(statement.Lines), len(statement.Pending), balance)
	for _, line := range statement.Lines[max(0, len(statement.Lines)-shownLines):] {
		fmt.Fprintf(c.out, "      %s  %s  %q\n", line.Date, line.Amount, line.Description)
	}
}

func (c commands) oneAccount(ctx context.Context, tokens akahu.Tokens, account akahu.Account, window feed.Window,
	handle func(context.Context, feed.Statement) error) error {
	ctx, cancel := context.WithTimeout(ctx, accountTimeout)
	defer cancel()
	statement, err := feed.Read(ctx, c.client, tokens, account, window)
	if err != nil {
		return err
	}
	return handle(ctx, statement)
}
