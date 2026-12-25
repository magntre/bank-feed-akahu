package feed

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
	"github.com/magntre/bank-feed-akahu/internal/money"
)

const maxDescription = 500

type Source interface {
	Transactions(ctx context.Context, tokens akahu.Tokens, account string, start, end time.Time) ([]akahu.Transaction, error)
	Pending(ctx context.Context, tokens akahu.Tokens, account string) ([]akahu.Transaction, error)
}

type Line struct {
	ID          string
	PreviousID  string
	Date        string
	Amount      money.Amount
	Description string
}

type Statement struct {
	From    string
	To      string
	Lines   []Line
	Pending []Line
	Balance *money.Amount
}

type Window struct {
	Now  time.Time
	Zone *time.Location
	Days int
}

func Read(ctx context.Context, source Source, tokens akahu.Tokens, account akahu.Account, window Window) (Statement, error) {
	balance, err := balanceOf(account)
	if err != nil {
		return Statement{}, err
	}
	year, month, day := window.Now.In(window.Zone).Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, window.Zone)
	first := today.AddDate(0, 0, 1-window.Days)
	statement := Statement{From: first.Format(time.DateOnly), To: today.Format(time.DateOnly), Balance: balance}

	settled, err := source.Transactions(ctx, tokens, account.ID, first.AddDate(0, 0, -1), today.AddDate(0, 0, 2))
	if err != nil {
		return Statement{}, err
	}
	for _, transaction := range settled {
		line := lineOf(transaction, window.Zone)
		if line.Date >= statement.From && line.Date <= statement.To {
			statement.Lines = append(statement.Lines, line)
		}
	}
	slices.SortFunc(statement.Lines, func(a, b Line) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.ID, b.ID))
	})

	pending, err := source.Pending(ctx, tokens, account.ID)
	if err != nil {
		return Statement{}, err
	}
	for _, transaction := range pending {
		statement.Pending = append(statement.Pending, lineOf(transaction, window.Zone))
	}
	return statement, nil
}

func balanceOf(account akahu.Account) (*money.Amount, error) {
	text := string(account.Balance.Current)
	if text == "" || text == "null" {
		return nil, nil
	}
	balance, err := money.Parse(text)
	if err != nil {
		return nil, err
	}
	return &balance, nil
}

func lineOf(transaction akahu.Transaction, zone *time.Location) Line {
	return Line{
		ID:          transaction.ID,
		PreviousID:  transaction.EarlierID,
		Date:        transaction.Date.In(zone).Format(time.DateOnly),
		Amount:      *transaction.Amount,
		Description: cut(transaction.Description),
	}
}

func cut(description string) string {
	characters := 0
	for position := range description {
		if characters == maxDescription {
			return description[:position]
		}
		characters++
	}
	return description
}
