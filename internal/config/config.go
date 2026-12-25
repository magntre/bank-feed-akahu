package config

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
)

type Config struct {
	Connections []Connection `json:"connections"`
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
	for i := range parsed.Connections {
		connection := &parsed.Connections[i]
		connection.AppTokenFile = within(directory, connection.AppTokenFile)
		connection.UserTokenFile = within(directory, connection.UserTokenFile)
	}
	return parsed, nil
}

func within(directory, path string) string {
	if filepath.IsAbs(path) {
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
