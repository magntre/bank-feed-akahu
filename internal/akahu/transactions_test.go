package akahu

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/money"
)

func page(id, next string) answer {
	return answer{status: 200, body: `{"success": true, "cursor": {"next": ` + next + `}, "items": [{"_id": "` + id +
		`", "_migrated": "old_` + id + `", "date": "2026-03-01T10:00:00.000Z", "description": "Shop", "amount": -4.5}]}`}
}

func readTransactions(t *testing.T, fake *service) ([]Transaction, error) {
	t.Helper()
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.FixedZone("", 13*60*60))
	return NewClient(fake, fake).Transactions(t.Context(), tokens(t), "acc_1", start, start.AddDate(0, 0, 1))
}

func TestTransactionsFollowsEveryPage(t *testing.T) {
	fake := &service{answers: []answer{page("t1", `"two&2"`), page("t2", "null")}}

	lines, err := readTransactions(t, fake)

	if err != nil || len(lines) != 2 || lines[0].ID != "t1" || lines[1].EarlierID != "old_t2" || *lines[1].Amount != -450 {
		t.Fatalf("lines %+v, error %v", lines, err)
	}
	const first = "https://api.akahu.io/v1/accounts/acc_1/transactions?"
	const span = "end=2026-03-01T11%3A00%3A00.000Z&start=2026-02-28T11%3A00%3A00.000Z"
	if got := fake.requests[0].URL.String(); got != first+span {
		t.Errorf("first request %s", got)
	}
	if got := fake.requests[1].URL.String(); got != first+"cursor=two%262&"+span {
		t.Errorf("second request %s", got)
	}
}

func TestTransactionsGivesNothingUnlessEveryPageIsGood(t *testing.T) {
	good := page("t1", `"two"`)
	item := func(members string) answer {
		return answer{status: 200, body: `{"success": true, "cursor": {}, "items": [{` + members + `}]}`}
	}
	cases := map[string]struct {
		second answer
		want   error
	}{
		"a page fails":    {answer{status: 500}, StatusError(500)},
		"tokens refused":  {answer{status: 401}, ErrReconnect},
		"no cursor":       {answer{status: 200, body: `{"success": true, "items": []}`}, ErrBadAnswer},
		"repeated cursor": {page("t2", `"two"`), errRepeated},
		"repeated line":   {page("t1", "null"), errRepeated},
		"no date":         {item(`"_id": "t2", "amount": 1`), errIncomplete},
		"no amount":       {item(`"_id": "t2", "date": "2026-03-01T10:00:00Z", "amount": null`), errIncomplete},
		"bad id":          {item(`"_id": "a b", "date": "2026-03-01T10:00:00Z", "amount": 1`), ErrBadAnswer},
		"three decimals":  {item(`"_id": "t2", "date": "2026-03-01T10:00:00Z", "amount": 1.005`), money.ErrInexact},
		"amount as text":  {item(`"_id": "t2", "date": "2026-03-01T10:00:00Z", "amount": "1"`), money.ErrInexact},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			lines, err := readTransactions(t, &service{answers: []answer{good, test.second}})

			if !errors.Is(err, test.want) || lines != nil {
				t.Errorf("lines %+v, error %v", lines, err)
			}
		})
	}
}

func TestTransactionsStopsAtTheHundredthPage(t *testing.T) {
	fake := &service{}
	for i := range maxPages + 1 {
		fake.answers = append(fake.answers, page("t"+strconv.Itoa(i), `"c`+strconv.Itoa(i)+`"`))
	}

	lines, err := readTransactions(t, fake)

	if !errors.Is(err, errEndless) || lines != nil || len(fake.requests) != maxPages {
		t.Errorf("%d lines after %d requests, error %v", len(lines), len(fake.requests), err)
	}
}

func TestPendingLines(t *testing.T) {
	body := `{"success": true, "items": [{"date": "2026-03-01T10:00:00.000Z", "description": "Shop", "amount": -4.5}]}`
	fake := &service{answers: []answer{{status: 200, body: body}}}

	lines, err := NewClient(fake, fake).Pending(t.Context(), tokens(t), "acc_1")

	if err != nil || len(lines) != 1 || *lines[0].Amount != -450 ||
		fake.requests[0].URL.Path != "/v1/accounts/acc_1/transactions/pending" {
		t.Errorf("lines %+v, error %v", lines, err)
	}

	fake = &service{answers: []answer{{status: 200, body: `{"success": true, "items": [{"amount": 1}]}`}}}
	if _, err := NewClient(fake, fake).Pending(t.Context(), tokens(t), "acc_1"); !errors.Is(err, errIncomplete) {
		t.Errorf("error %v", err)
	}
}

func TestAnAccountIdCannotLeaveItsPath(t *testing.T) {
	fake := &service{}
	client := NewClient(fake, fake)

	_, settled := client.Transactions(t.Context(), tokens(t), "../x", time.Time{}, time.Time{})
	_, pending := client.Pending(t.Context(), tokens(t), "a/b")

	if settled == nil || pending == nil || len(fake.requests) != 0 {
		t.Errorf("errors %v and %v after %d requests", settled, pending, len(fake.requests))
	}
}
