package feed

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
	"github.com/magntre/bank-feed-akahu/internal/money"
)

type source struct {
	settled []akahu.Transaction
	pending []akahu.Transaction
	failure error
	refused error
	start   time.Time
	end     time.Time
}

func (s *source) Transactions(_ context.Context, _ akahu.Tokens, _ string, start, end time.Time) ([]akahu.Transaction, error) {
	s.start, s.end = start, end
	return s.settled, s.refused
}

func (s *source) Pending(context.Context, akahu.Tokens, string) ([]akahu.Transaction, error) {
	return s.pending, s.failure
}

func at(t *testing.T, id, instant, description string) akahu.Transaction {
	t.Helper()
	date, err := time.Parse(time.RFC3339, instant)
	if err != nil {
		t.Fatal(err)
	}
	return akahu.Transaction{ID: id, Date: date, Amount: new(money.Amount(-100)), Description: description}
}

func window(t *testing.T, instant string, days int) Window {
	t.Helper()
	zone, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	now, err := time.Parse(time.RFC3339, instant)
	if err != nil {
		t.Fatal(err)
	}
	return Window{Now: now, Zone: zone, Days: days}
}

func TestReadKeepsTheLocalDatesOfTheWindow(t *testing.T) {
	fake := &source{
		settled: []akahu.Transaction{
			at(t, "after", "2026-04-06T12:00:00Z", ""),
			at(t, "last", "2026-04-06T11:59:59Z", ""),
			at(t, "first", "2026-04-04T11:00:00Z", ""),
			at(t, "before", "2026-04-04T10:59:59Z", ""),
		},
		pending: []akahu.Transaction{at(t, "", "2026-04-06T12:00:00Z", "")},
	}

	statement, err := Read(t.Context(), fake, akahu.Tokens{}, akahu.Account{ID: "acc_1"},
		window(t, "2026-04-05T13:00:00Z", 2))

	if err != nil || statement.From != "2026-04-05" || statement.To != "2026-04-06" {
		t.Fatalf("statement %+v, error %v", statement, err)
	}
	if len(statement.Lines) != 2 || statement.Lines[0].ID != "first" || statement.Lines[1].ID != "last" ||
		statement.Lines[0].Date != "2026-04-05" || statement.Lines[1].Date != "2026-04-06" {
		t.Errorf("lines %+v", statement.Lines)
	}
	if len(statement.Pending) != 1 || statement.Pending[0].Date != "2026-04-07" || statement.Balance != nil {
		t.Errorf("pending %+v, balance %v", statement.Pending, statement.Balance)
	}
	if got := fake.start.UTC().Format(time.RFC3339); got != "2026-04-03T11:00:00Z" {
		t.Errorf("start %s", got)
	}
	if got := fake.end.UTC().Format(time.RFC3339); got != "2026-04-07T12:00:00Z" {
		t.Errorf("end %s", got)
	}
}

func TestReadCutsDescriptionsByCharacters(t *testing.T) {
	long := strings.Repeat("ā", 501)
	fake := &source{settled: []akahu.Transaction{at(t, "a", "2026-04-05T00:00:00Z", long)}}

	statement, err := Read(t.Context(), fake, akahu.Tokens{}, akahu.Account{}, window(t, "2026-04-05T01:00:00Z", 1))

	if err != nil || len(statement.Lines) != 1 || statement.Lines[0].Description != strings.Repeat("ā", 500) {
		t.Errorf("lines %+v, error %v", statement.Lines, err)
	}
}

func TestReadGivesNothingWhenAPartFails(t *testing.T) {
	failure := errors.New("no pending")
	account := akahu.Account{}
	fake := &source{settled: []akahu.Transaction{at(t, "a", "2026-04-05T00:00:00Z", "")}, failure: failure}

	statement, err := Read(t.Context(), fake, akahu.Tokens{}, account, window(t, "2026-04-05T01:00:00Z", 1))

	if !errors.Is(err, failure) || statement.Lines != nil {
		t.Errorf("statement %+v, error %v", statement, err)
	}

	fake.failure, fake.refused = nil, failure
	statement, err = Read(t.Context(), fake, akahu.Tokens{}, account, window(t, "2026-04-05T01:00:00Z", 1))

	if !errors.Is(err, failure) || statement.Lines != nil {
		t.Errorf("statement %+v, error %v", statement, err)
	}

	account.Balance.Current = []byte("1.005")
	if _, err := Read(t.Context(), fake, akahu.Tokens{}, account, window(t, "2026-04-05T01:00:00Z", 1)); !errors.Is(err, money.ErrInexact) {
		t.Errorf("error %v", err)
	}
}

func TestReadTakesANullBalanceAsNotGiven(t *testing.T) {
	account := akahu.Account{}
	account.Balance.Current = []byte("null")

	statement, err := Read(t.Context(), &source{}, akahu.Tokens{}, account, window(t, "2026-04-05T01:00:00Z", 1))

	if err != nil || statement.Balance != nil {
		t.Errorf("balance %v, error %v", statement.Balance, err)
	}
}
