package main

import (
	"context"
	"crypto/x509"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
)

const configuration = `{"time_zone": "Pacific/Auckland", "connections": [
  {"name": "first", "tenant": "tenant-one", "app_token_file": "first.app", "user_token_file": "first.user",
   "accounts": [{"akahu_id": "acc_old", "bank_account_id": "bank-one"},
                {"akahu_id": "acc_missing", "bank_account_id": "bank-two"}]},
  {"name": "second", "tenant": "tenant-two", "app_token_file": "second.app", "user_token_file": "second.user"}
]}`

type sourceFunc func(akahu.Tokens) ([]akahu.Account, error)

func (source sourceFunc) Accounts(_ context.Context, tokens akahu.Tokens) ([]akahu.Account, error) {
	return source(tokens)
}

func (sourceFunc) Transactions(context.Context, akahu.Tokens, string, time.Time, time.Time) ([]akahu.Transaction, error) {
	return nil, nil
}

func (sourceFunc) Pending(context.Context, akahu.Tokens, string) ([]akahu.Transaction, error) {
	return nil, nil
}

func files(contents map[string]string) fileReader {
	return func(path string) ([]byte, error) {
		content, found := contents[path]
		if !found {
			return nil, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
		}
		return []byte(content), nil
	}
}

func connected(source bankSource) func(*x509.CertPool) bankSource {
	return func(*x509.CertPool) bankSource { return source }
}

func trusting(t *testing.T, contents map[string]string) fileReader {
	t.Helper()
	with := maps.Clone(contents)
	with[providerRootsFile] = authority(t)
	return files(with)
}

func runWith(t *testing.T, contents map[string]string, source sourceFunc, arguments ...string) (int, string, string) {
	t.Helper()
	var out, errors strings.Builder
	code := run(t.Context(), arguments,
		commands{connect: connected(source), read: trusting(t, contents), out: &out, errors: &errors})
	return code, out.String(), errors.String()
}

func TestRunRefusesWhatItCannotUse(t *testing.T) {
	cases := map[string]struct {
		arguments []string
		want      string
	}{
		"no command":      {nil, "usage: bank-feed-akahu"},
		"unknown command": {[]string{"send", "config.json"}, "usage: bank-feed-akahu"},
		"no file":         {[]string{"accounts"}, "usage: bank-feed-akahu"},
		"unreadable file": {[]string{"accounts", "none.json"}, "none.json"},
		"bad config":      {[]string{"accounts", "empty.json"}, "no connection"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			code, _, errors := runWith(t, map[string]string{"empty.json": "{}"}, nil, test.arguments...)

			if code != exitUsage || !strings.Contains(errors, test.want) {
				t.Errorf("code %d, errors %q", code, errors)
			}
		})
	}
}

func TestAccountsGoesOnAfterAConnectionFails(t *testing.T) {
	contents := map[string]string{
		"dir/config.json": configuration,
		"dir/first.app":   "marker-app\n", "dir/first.user": "marker-user\n",
		"dir/second.app": "marker-app",
	}
	source := func(akahu.Tokens) ([]akahu.Account, error) {
		return []akahu.Account{{
			ID: "acc_new", EarlierID: "acc_old", Name: "Every\x1b[2Jday", Type: "CHECKING",
			Status: "ACTIVE", Balance: akahu.Balance{Currency: "NZD"},
		}}, nil
	}

	code, out, errors := runWith(t, contents, source, "accounts", "dir/config.json")

	want := `connection "first", tenant "tenant-one"
  acc_new  CHECKING  NZD  ACTIVE  -  "Every\x1b[2Jday"  -> bank account "bank-one", configured by its earlier id acc_old
  acc_missing is configured and the service does not list it
`
	if code != exitFailed || out != want {
		t.Errorf("code %d, output:\n%s", code, out)
	}
	if !strings.Contains(errors, `connection "second"`) || !strings.Contains(errors, "user token file cannot be read") {
		t.Errorf("errors %q", errors)
	}
	if strings.Contains(out+errors, "marker-") || strings.Contains(errors, "second.user") {
		t.Errorf("a token or a token path is shown: %q %q", out, errors)
	}
}

func TestAccountsExitCode(t *testing.T) {
	contents := map[string]string{
		"dir/config.json": configuration,
		"dir/first.app":   "a", "dir/first.user": "u", "dir/second.app": "a", "dir/second.user": "u",
	}
	listed := []akahu.Account{{ID: "acc_old"}, {ID: "acc_missing"}}
	cases := map[string]struct {
		accounts []akahu.Account
		failure  error
		want     int
	}{
		"all listed":            {listed, nil, 0},
		"a configured unlisted": {listed[:1], nil, exitFailed},
		"one account twice":     {[]akahu.Account{{ID: "acc_missing", EarlierID: "acc_old"}}, nil, exitFailed},
		"the service fails":     {listed, akahu.ErrReconnect, exitFailed},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			asked := 0
			source := func(akahu.Tokens) ([]akahu.Account, error) {
				asked++
				if asked == 1 && test.failure != nil {
					return nil, test.failure
				}
				return test.accounts, nil
			}

			code, _, errors := runWith(t, contents, source, "accounts", "dir/config.json")

			if code != test.want || asked != 2 {
				t.Errorf("code %d after %d connections, errors %q", code, asked, errors)
			}
		})
	}
}

func TestTimerStopsWithTheRun(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := (timer{}).Wait(ctx, time.Hour); err == nil {
		t.Error("the wait outlasted the run")
	}
}

func TestAccountsGivesEachTokenItsPlace(t *testing.T) {
	contents := map[string]string{
		"dir/config.json": configuration,
		"dir/first.app":   " app1\n", "dir/first.user": "user1\n",
		"dir/second.app": "app2", "dir/second.user": "user2",
	}
	var got []akahu.Tokens
	source := func(tokens akahu.Tokens) ([]akahu.Account, error) {
		got = append(got, tokens)
		return nil, nil
	}

	runWith(t, contents, source, "accounts", "dir/config.json")

	var want []akahu.Tokens
	for _, pair := range [][2]string{{"app1", "user1"}, {"app2", "user2"}} {
		tokens, err := akahu.NewTokens(pair[0], pair[1])
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, tokens)
	}
	if !slices.Equal(got, want) {
		t.Error("the tokens did not reach the client as their files hold them")
	}
}

func TestAccountsSaysWhatItDidNotTry(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out, errors strings.Builder
	read := trusting(t, map[string]string{"dir/config.json": configuration})

	code := run(ctx, []string{"accounts", "dir/config.json"},
		commands{connect: connected(nil), read: read, out: &out, errors: &errors})

	if code != exitFailed || strings.Count(errors.String(), "not tried") != 2 {
		t.Errorf("code %d, errors %q", code, errors.String())
	}
}

func TestAccountsPrintsNoControlCharacters(t *testing.T) {
	contents := map[string]string{
		"dir/config.json": configuration,
		"dir/first.app":   "a", "dir/first.user": "u", "dir/second.app": "a", "dir/second.user": "u",
	}
	escape := "\x1b[2J"
	source := func(akahu.Tokens) ([]akahu.Account, error) {
		account := akahu.Account{ID: "acc_old", Name: escape, Number: escape, Type: escape, Status: escape}
		account.Balance.Currency = escape
		return []akahu.Account{account}, nil
	}

	_, out, _ := runWith(t, contents, source, "accounts", "dir/config.json")

	if strings.Contains(out, "\x1b") {
		t.Errorf("output %q", out)
	}
}

func TestAccountsFindsBothIdsOfOneAccountAcrossConnections(t *testing.T) {
	contents := map[string]string{
		"dir/config.json": strings.Replace(configuration, `"second.user"`,
			`"second.user", "accounts": [{"akahu_id": "acc_new", "bank_account_id": "bank-three"}]`, 1),
		"dir/first.app": "a", "dir/first.user": "u", "dir/second.app": "a", "dir/second.user": "u",
	}
	source := func(akahu.Tokens) ([]akahu.Account, error) {
		return []akahu.Account{{ID: "acc_new", EarlierID: "acc_old"}}, nil
	}

	code, out, _ := runWith(t, contents, source, "accounts", "dir/config.json")

	if code != exitFailed || !strings.Contains(out, "acc_new and acc_old are one account and both are configured") {
		t.Errorf("code %d, output %q", code, out)
	}
}

func TestTimerEndsWhenTheWaitIsOver(t *testing.T) {
	if err := (timer{}).Wait(t.Context(), time.Nanosecond); err != nil {
		t.Error(err)
	}
}
