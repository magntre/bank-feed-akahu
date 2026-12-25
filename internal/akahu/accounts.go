package akahu

import (
	"context"
	"encoding/json/jsontext"
	"regexp"
)

var accountID = regexp.MustCompile(`^[A-Za-z0-9_]{1,128}$`)

func ValidAccountID(id string) bool {
	return accountID.MatchString(id)
}

type Account struct {
	ID        string  `json:"_id"`
	EarlierID string  `json:"_migrated"`
	Name      string  `json:"name"`
	Number    string  `json:"formatted_account"`
	Type      string  `json:"type"`
	Status    string  `json:"status"`
	Balance   Balance `json:"balance"`
}

type Balance struct {
	Currency string         `json:"currency"`
	Current  jsontext.Value `json:"current"`
}

func (c *Client) Accounts(ctx context.Context, tokens Tokens) ([]Account, error) {
	accounts, err := getItems[Account](ctx, c, tokens, "/accounts")
	if err != nil {
		return nil, err
	}
	for _, account := range accounts {
		if !ValidAccountID(account.ID) || (account.EarlierID != "" && !ValidAccountID(account.EarlierID)) {
			return nil, ErrBadAnswer
		}
	}
	return accounts, nil
}
