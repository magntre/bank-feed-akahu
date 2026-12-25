package config

import (
	"strings"
	"testing"
)

const connection = `{"name": "a", "tenant": "t", "app_token_file": "app", "user_token_file": "/secrets/user",
 "accounts": [{"akahu_id": "acc_1", "bank_account_id": "b1"}]}`

func wrap(connections ...string) []byte {
	return []byte(`{"connections": [` + strings.Join(connections, ",") + `]}`)
}

func TestParsePlacesRelativeTokenFilesBesideTheConfiguration(t *testing.T) {
	parsed, err := Parse(wrap(connection), "/etc/feed")

	if err != nil {
		t.Fatal(err)
	}
	got := parsed.Connections[0]
	if got.AppTokenFile != "/etc/feed/app" || got.UserTokenFile != "/secrets/user" {
		t.Errorf("token files %q and %q", got.AppTokenFile, got.UserTokenFile)
	}

	parsed, err = Parse(wrap(strings.Replace(connection, "/secrets/user", "user", 1)), "/etc/feed")

	if err != nil || parsed.Connections[0].UserTokenFile != "/etc/feed/user" {
		t.Errorf("user token file %+v, error %v", parsed.Connections, err)
	}
}

func TestParseRefuses(t *testing.T) {
	other := strings.NewReplacer(`"a"`, `"other"`).Replace(connection)
	change := func(old, new string) []byte { return wrap(strings.Replace(connection, old, new, 1)) }
	cases := map[string]struct {
		data []byte
		want string
	}{
		"not JSON":             {[]byte("connections"), "not the expected JSON"},
		"unknown member":       {change(`"tenant"`, `"url": "x", "tenant"`), "not the expected JSON"},
		"no connection":        {wrap(), "no connection"},
		"no name":              {change(`"a"`, `""`), "connection 1 has no name"},
		"same name":            {wrap(connection, connection), "two connections"},
		"no tenant":            {change(`"t"`, `""`), "no tenant"},
		"no token file":        {change(`"app"`, `""`), "both token files"},
		"account id with path": {change(`"acc_1"`, `"acc_1/../x"`), "account 1: akahu_id is not"},
		"no bank account":      {change(`"b1"`, `""`), "no bank_account_id"},
		"account twice":        {wrap(connection, strings.Replace(other, "b1", "b2", 1)), "configured twice"},
		"bank account twice":   {wrap(connection, strings.Replace(other, "acc_1", "acc_2", 1)), "which another account feeds"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(test.data, ".")

			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error %v, want %q", err, test.want)
			}
		})
	}
}
