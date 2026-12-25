package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/config"
	"github.com/magntre/bank-feed-akahu/internal/feed"
	"github.com/magntre/bank-feed-akahu/internal/send"
)

const longWindowEvery = 30 * 24 * time.Hour

type history struct {
	sent time.Time
	long time.Time
}

func (h history) needsLong(started time.Time, settings config.Config) bool {
	reachedUntil := h.sent.In(settings.Zone).AddDate(0, 0, settings.Days-1).Format(time.DateOnly)
	return started.Sub(h.long) >= longWindowEvery ||
		reachedUntil < started.Add(runTimeout).In(settings.Zone).Format(time.DateOnly)
}

func (c commands) daily(ctx context.Context, settings config.Config) int {
	histories := map[string]history{}
	for turn := 0; ; turn++ {
		started := c.now()
		c.send(ctx, inTurn(settings, turn), started, histories)
		if c.wait(ctx, settings.Interval-c.now().Sub(started)) != nil {
			return 0
		}
	}
}

func inTurn(settings config.Config, turn int) config.Config {
	if len(settings.Connections) == 0 {
		return settings
	}
	connections := rotated(settings.Connections, turn)
	for i := range connections {
		connections[i].Accounts = rotated(connections[i].Accounts, turn/len(connections))
	}
	settings.Connections = connections
	return settings
}

func rotated[T any](items []T, by int) []T {
	if len(items) == 0 {
		return items
	}
	return slices.Concat(items[by%len(items):], items[:by%len(items)])
}

func (c commands) send(ctx context.Context, settings config.Config, started time.Time, histories map[string]history) {
	stop := ctx
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	fmt.Fprintf(c.out, "run started %s\n", started.Format(time.RFC3339))
	outcome := "with failures"
	defer func() {
		if stop.Err() != nil {
			outcome = "because it was stopped"
		}
		fmt.Fprintf(c.out, "run ended %s %s\n", c.now().Format(time.RFC3339), outcome)
	}()
	roots, err := readRoots(c.read)
	if err != nil {
		fmt.Fprintln(c.errors, err)
		return
	}
	c.client = c.connect(roots)
	sender, disconnect, err := c.platform(ctx, *settings.Core)
	if err != nil {
		fmt.Fprintf(c.errors, "nothing is sent: %v\n", err)
		return
	}
	defer disconnect()
	isLong := func(account config.Account) bool {
		return histories[account.BankAccountID].needsLong(started, settings)
	}
	days := func(account config.Account) int {
		if isLong(account) {
			return settings.LongDays
		}
		return settings.Days
	}
	deliver := func(ctx context.Context, connection config.Connection, account config.Account, statement feed.Statement, read time.Time) error {
		to := send.Destination{Tenant: connection.Tenant, BankAccount: account.BankAccountID}
		result, err := sender.Send(ctx, to, statement, read)
		if err != nil {
			return err
		}
		c.report(statement, result)
		past := histories[account.BankAccountID]
		if isLong(account) {
			past.long = started
		}
		past.sent = started
		histories[account.BankAccountID] = past
		return nil
	}
	if c.eachAccount(ctx, settings, days, deliver) == 0 {
		outcome = "without failures"
	}
}

func (c commands) report(statement feed.Statement, result send.Result) {
	fmt.Fprintf(c.out, "    %s to %s: %d added, %d known, %d changed, %d held, %d before the start, %d gone\n",
		statement.From, statement.To, result.Added, result.Known, result.Changed, result.Held, result.BeforeStart, result.Gone)
	if result.LeftOut > 0 {
		fmt.Fprintf(c.out, "    %d pending lines are not sent: a zero amount, or more than one request holds\n", result.LeftOut)
	}
}
