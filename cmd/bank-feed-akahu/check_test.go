package main

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
	"github.com/magntre/bank-feed-akahu/internal/money"
)

type bank struct {
	listed   []akahu.Account
	failures map[string]error
	read     []string
}

func (b *bank) Accounts(context.Context, akahu.Tokens) ([]akahu.Account, error) {
	return b.listed, nil
}

func (b *bank) Transactions(_ context.Context, _ akahu.Tokens, account string, _, _ time.Time) ([]akahu.Transaction, error) {
	b.read = append(b.read, account)
	if err := b.failures[account]; err != nil {
		return nil, err
	}
	var lines []akahu.Transaction
	for day := 1; day <= 6; day++ {
		lines = append(lines, akahu.Transaction{
			ID: "line_" + strconv.Itoa(day), Date: time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC),
			Amount: new(money.Amount(-450 * day)), Description: "shop " + strconv.Itoa(day) + "\x1b",
		})
	}
	return lines, nil
}

func (b *bank) Pending(context.Context, akahu.Tokens, string) ([]akahu.Transaction, error) {
	return nil, nil
}

func held(id, currency string) akahu.Account {
	account := akahu.Account{ID: id}
	account.Balance.Currency = currency
	account.Balance.Current = []byte("-12.5")
	return account
}

func checkWith(t *testing.T, fake *bank) (int, string, string) {
	t.Helper()
	contents := map[string]string{
		"dir/config.json": configuration,
		"dir/first.app":   "a", "dir/first.user": "u", "dir/second.app": "a", "dir/second.user": "u",
	}
	var out, errors strings.Builder
	now := func() time.Time { return time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC) }
	code := run(t.Context(), []string{"check", "dir/config.json"},
		commands{connect: connected(fake), read: trusting(t, contents), now: now, out: &out, errors: &errors})
	return code, out.String(), errors.String()
}

func TestCheckShowsWhatItRead(t *testing.T) {
	fake := &bank{listed: []akahu.Account{held("acc_old", "NZD"), held("acc_missing", "AUD")}}

	code, out, errors := checkWith(t, fake)

	want := `connection "first", tenant "tenant-one"
  acc_old -> bank account "bank-one"
    2026-02-09 to 2026-03-10: 6 settled, 0 pending, balance -12.50 NZD
      2026-03-02  -9.00  "shop 2\x1b"
      2026-03-03  -13.50  "shop 3\x1b"
      2026-03-04  -18.00  "shop 4\x1b"
      2026-03-05  -22.50  "shop 5\x1b"
      2026-03-06  -27.00  "shop 6\x1b"
  acc_missing -> bank account "bank-two"
    skipped: only NZD accounts are read
connection "second", tenant "tenant-two"
  no account is configured
`
	if code != 0 || out != want || errors != "" || len(fake.read) != 1 {
		t.Errorf("code %d, read %v, errors %q, output:\n%s", code, fake.read, errors, out)
	}
}

func TestCheckFailures(t *testing.T) {
	both := []akahu.Account{held("acc_old", "NZD"), held("acc_missing", "NZD")}
	moved := held("acc_missing", "NZD")
	moved.EarlierID = "acc_old"
	cases := map[string]struct {
		bank *bank
		read int
		want string
	}{
		"one account fails": {&bank{listed: both, failures: map[string]error{"acc_old": akahu.ErrBadAnswer}}, 2, "cannot be used"},
		"tokens refused":    {&bank{listed: both, failures: map[string]error{"acc_old": akahu.ErrReconnect}}, 1, "acc_missing: not tried"},
		"not listed":        {&bank{listed: both[1:]}, 1, "does not list it"},
		"configured twice":  {&bank{listed: []akahu.Account{moved}}, 0, "one account and both are configured"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			code, _, errors := checkWith(t, test.bank)

			if code != exitFailed || len(test.bank.read) != test.read || !strings.Contains(errors, test.want) {
				t.Errorf("code %d, read %v, errors %q", code, test.bank.read, errors)
			}
		})
	}
}

func TestCheckReadsAnAccountConfiguredByItsEarlierId(t *testing.T) {
	moved := held("acc_new", "NZD")
	moved.EarlierID = "acc_old"
	fake := &bank{listed: []akahu.Account{moved, held("acc_missing", "NZD")}}

	code, _, errors := checkWith(t, fake)

	if code != 0 || !slices.Equal(fake.read, []string{"acc_new", "acc_missing"}) {
		t.Errorf("code %d, read %v, errors %q", code, fake.read, errors)
	}
}

func TestAnAccountListedUnderItsOwnIdWinsOverOneThatMovedFromIt(t *testing.T) {
	moved := held("acc_new", "NZD")
	moved.EarlierID = "acc_old"
	listed := []akahu.Account{moved, held("acc_old", "NZD"), held("acc_missing", "NZD")}
	fake := &bank{listed: listed}

	checkWith(t, fake)

	if !slices.Equal(fake.read, []string{"acc_old", "acc_missing"}) {
		t.Errorf("read %v", fake.read)
	}

	_, out, _ := runWith(t, map[string]string{
		"dir/config.json": configuration,
		"dir/first.app":   "a", "dir/first.user": "u", "dir/second.app": "a", "dir/second.user": "u",
	}, func(akahu.Tokens) ([]akahu.Account, error) { return listed, nil }, "accounts", "dir/config.json")

	if strings.Contains(out, "configured by its earlier id") {
		t.Errorf("output:\n%s", out)
	}
}
