package fakeprovider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
	"github.com/magntre/bank-feed-akahu/internal/feed"
)

type inMemory struct{ handler http.Handler }

func (m inMemory) Do(request *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	m.handler.ServeHTTP(recorder, request)
	return recorder.Result(), nil
}

func (inMemory) Wait(context.Context, time.Duration) error { return nil }

func TestTheClientReadsTheFake(t *testing.T) {
	now := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	fake := inMemory{New(func() time.Time { return now }, "marker-app", "marker-user")}
	client := akahu.NewClient(fake, fake)
	tokens, err := akahu.NewTokens("marker-app", "marker-user")
	if err != nil {
		t.Fatal(err)
	}

	accounts, err := client.Accounts(t.Context(), tokens)
	if err != nil || len(accounts) != 2 {
		t.Fatalf("accounts %v, error %v", accounts, err)
	}
	statement, err := feed.Read(t.Context(), client, tokens, accounts[0], feed.Window{Now: now, Zone: time.UTC, Days: 30})

	if err != nil || len(statement.Lines) != 3 || len(statement.Pending) != 1 || statement.Balance.String() != "1234.56" {
		t.Errorf("statement %+v, error %v", statement, err)
	}
}

func TestTheFakeRefusesOtherTokens(t *testing.T) {
	fake := inMemory{New(time.Now, "marker-app", "marker-user")}
	tokens, err := akahu.NewTokens("marker-app", "other")
	if err != nil {
		t.Fatal(err)
	}

	_, err = akahu.NewClient(fake, fake).Accounts(t.Context(), tokens)

	if !errors.Is(err, akahu.ErrReconnect) {
		t.Errorf("error %v", err)
	}
}
