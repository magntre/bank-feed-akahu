package config

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
)

const (
	defaultWindowDays = 30
	maxWindowDays     = 730
	defaultLongDays   = 90

	defaultIntervalHours = 24
	maxIntervalHours     = 168
)

var bankAccountID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Config struct {
	TimeZone       string         `json:"time_zone"`
	WindowDays     *int           `json:"window_days"`
	LongWindowDays *int           `json:"long_window_days"`
	IntervalHours  *int           `json:"interval_hours"`
	Core           *Core          `json:"core"`
	Connections    []Connection   `json:"connections"`
	Zone           *time.Location `json:"-"`
	Days           int            `json:"-"`
	LongDays       int            `json:"-"`
	Interval       time.Duration  `json:"-"`
}

type Core struct {
	Address    string `json:"address"`
	CAFile     string `json:"ca_file"`
	SecretFile string `json:"secret_file"`
}

type Connection struct {
	Name          string    `json:"name"`
	Tenant        string    `json:"tenant"`
	AppTokenFile  string    `json:"app_token_file"`
	UserTokenFile string    `json:"user_token_file"`
	Accounts      []Account `json:"accounts"`
}

type Account struct {
	AkahuID       string `json:"akahu_id"`
	BankAccountID string `json:"bank_account_id"`
}

func Parse(data []byte, directory string) (Config, error) {
	var parsed Config
	if err := json.Unmarshal(data, &parsed, json.RejectUnknownMembers(true)); err != nil {
		return Config{}, fmt.Errorf("the configuration is not the expected JSON: %w", err)
	}
	if err := parsed.check(); err != nil {
		return Config{}, err
	}
	if err := parsed.setWindow(); err != nil {
		return Config{}, err
	}
	if parsed.Core != nil {
		parsed.Core.CAFile = within(directory, parsed.Core.CAFile)
		parsed.Core.SecretFile = within(directory, parsed.Core.SecretFile)
	}
	for i := range parsed.Connections {
		connection := &parsed.Connections[i]
		connection.AppTokenFile = within(directory, connection.AppTokenFile)
		connection.UserTokenFile = within(directory, connection.UserTokenFile)
	}
	return parsed, nil
}

func (c *Config) setWindow() error {
	if c.TimeZone == "" || c.TimeZone == "Local" {
		return errors.New("time_zone must name a time zone, such as Pacific/Auckland")
	}
	zone, err := time.LoadLocation(c.TimeZone)
	if err != nil {
		return fmt.Errorf("time_zone %q is not a known time zone", c.TimeZone)
	}
	c.Zone, c.Days = zone, defaultWindowDays
	if c.WindowDays != nil {
		c.Days = *c.WindowDays
	}
	if c.Days < 1 || c.Days > maxWindowDays {
		return fmt.Errorf("window_days is not 1 to %d", maxWindowDays)
	}
	c.LongDays = max(defaultLongDays, c.Days)
	if c.LongWindowDays != nil {
		c.LongDays = *c.LongWindowDays
	}
	if c.LongDays < c.Days || c.LongDays > maxWindowDays {
		return fmt.Errorf("long_window_days is not window_days (%d) to %d", c.Days, maxWindowDays)
	}
	hours := defaultIntervalHours
	if c.IntervalHours != nil {
		hours = *c.IntervalHours
	}
	if hours < 1 || hours > maxIntervalHours {
		return fmt.Errorf("interval_hours is not 1 to %d", maxIntervalHours)
	}
	c.Interval = time.Duration(hours) * time.Hour
	return nil
}

func (c Config) Sending() error {
	if c.Core == nil || c.Core.Address == "" || c.Core.CAFile == "" || c.Core.SecretFile == "" {
		return errors.New("run needs core with its address, ca_file and secret_file")
	}
	if time.Duration(c.Days)*24*time.Hour <= c.Interval {
		return errors.New("window_days must cover more than interval_hours, or dates between two runs are not read")
	}
	accounts := 0
	for _, connection := range c.Connections {
		for _, account := range connection.Accounts {
			if !bankAccountID.MatchString(account.BankAccountID) {
				return fmt.Errorf("connection %q: the bank_account_id of %s is not a UUID in lower case with hyphens",
					connection.Name, account.AkahuID)
			}
			accounts++
		}
	}
	if accounts == 0 {
		return errors.New("run needs an account to send")
	}
	return nil
}

func within(directory, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(directory, path)
}

func (c Config) check() error {
	if len(c.Connections) == 0 {
		return errors.New("the configuration has no connection")
	}
	names := map[string]bool{}
	providerAccounts := map[string]bool{}
	bankAccounts := map[string]bool{}
	for position, connection := range c.Connections {
		switch {
		case connection.Name == "":
			return fmt.Errorf("connection %d has no name", position+1)
		case names[connection.Name]:
			return fmt.Errorf("two connections are named %q", connection.Name)
		case connection.Tenant == "":
			return fmt.Errorf("connection %q has no tenant", connection.Name)
		case connection.AppTokenFile == "" || connection.UserTokenFile == "":
			return fmt.Errorf("connection %q does not name both token files", connection.Name)
		}
		names[connection.Name] = true
		for i, account := range connection.Accounts {
			switch {
			case !akahu.ValidAccountID(account.AkahuID):
				return fmt.Errorf("connection %q, account %d: akahu_id is not 1 to 128 letters, digits or underscores",
					connection.Name, i+1)
			case account.BankAccountID == "":
				return fmt.Errorf("connection %q: account %s has no bank_account_id", connection.Name, account.AkahuID)
			case providerAccounts[account.AkahuID]:
				return fmt.Errorf("connection %q: account %s is configured twice", connection.Name, account.AkahuID)
			case bankAccounts[account.BankAccountID]:
				return fmt.Errorf("connection %q: account %s feeds the bank account %q, which another account feeds",
					connection.Name, account.AkahuID, account.BankAccountID)
			}
			providerAccounts[account.AkahuID] = true
			bankAccounts[account.BankAccountID] = true
		}
	}
	return nil
}
