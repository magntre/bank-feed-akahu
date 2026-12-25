package config

import (
	"strings"
	"testing"
	"time"
)

const connection = `{"name": "a", "tenant": "t", "app_token_file": "app", "user_token_file": "/secrets/user",
 "accounts": [{"akahu_id": "acc_1", "bank_account_id": "b1"}]}`

func wrap(connections ...string) []byte {
	return []byte(`{"time_zone": "Pacific/Auckland", "connections": [` + strings.Join(connections, ",") + `]}`)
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
		"no time zone":         {[]byte(strings.Replace(string(wrap(connection)), "Pacific/Auckland", "", 1)), "must name a time zone"},
		"the zone of the host": {[]byte(strings.Replace(string(wrap(connection)), "Pacific/Auckland", "Local", 1)), "must name a time zone"},
		"unknown time zone":    {[]byte(strings.Replace(string(wrap(connection)), "Pacific/Auckland", "Nowhere/Here", 1)), "not a known"},
		"no window":            {[]byte(strings.Replace(string(wrap(connection)), "{", `{"window_days": 0, `, 1)), "window_days"},
		"window too long":      {[]byte(strings.Replace(string(wrap(connection)), "{", `{"window_days": 731, `, 1)), "window_days"},
		"long window short":    {[]byte(strings.Replace(string(wrap(connection)), "{", `{"long_window_days": 29, `, 1)), "window_days (30)"},
		"long window long":     {[]byte(strings.Replace(string(wrap(connection)), "{", `{"long_window_days": 731, `, 1)), "long_window_days"},
		"no interval":          {[]byte(strings.Replace(string(wrap(connection)), "{", `{"interval_hours": 0, `, 1)), "interval_hours"},
		"interval too long":    {[]byte(strings.Replace(string(wrap(connection)), "{", `{"interval_hours": 169, `, 1)), "interval_hours"},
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

func TestParseSetsTheWindow(t *testing.T) {
	parsed, err := Parse(wrap(connection), ".")
	if err != nil || parsed.Days != 30 || parsed.Zone.String() != "Pacific/Auckland" {
		t.Errorf("window %d in %v, error %v", parsed.Days, parsed.Zone, err)
	}

	parsed, err = Parse([]byte(strings.Replace(string(wrap(connection)), "{", `{"window_days": 730, `, 1)), ".")

	if err != nil || parsed.Days != 730 {
		t.Errorf("window %d, error %v", parsed.Days, err)
	}
}

func TestParseSetsWhatSendingUses(t *testing.T) {
	file := strings.Replace(string(wrap(connection)), "{",
		`{"window_days": 100, "interval_hours": 168, "core": {"address": "a:1", "ca_file": "ca", "secret_file": "/s"}, `, 1)

	parsed, err := Parse([]byte(file), "/etc/feed")

	if err != nil || parsed.LongDays != 100 || parsed.Interval != 168*time.Hour ||
		parsed.Core.CAFile != "/etc/feed/ca" || parsed.Core.SecretFile != "/s" {
		t.Errorf("%+v, %v", parsed, err)
	}
}
