package akahu

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/money"
)

const (
	maxPages        = 100
	queryTimeFormat = "2006-01-02T15:04:05.000Z"
)

var (
	errIncomplete = errors.New("a line lacks its date or amount")
	errRepeated   = errors.New("a line or a page is given twice")
	errEndless    = errors.New("the pages do not end")
)

type Transaction struct {
	ID          string        `json:"_id"`
	EarlierID   string        `json:"_migrated"`
	Date        time.Time     `json:"date"`
	Description string        `json:"description"`
	Amount      *money.Amount `json:"amount"`
}

type cursor struct {
	Next string `json:"next"`
}

func (c *Client) Transactions(ctx context.Context, tokens Tokens, account string, start, end time.Time) ([]Transaction, error) {
	path, err := accountPath(account, "/transactions")
	if err != nil {
		return nil, err
	}
	query := url.Values{
		"start": {start.UTC().Format(queryTimeFormat)},
		"end":   {end.UTC().Format(queryTimeFormat)},
	}
	var all []Transaction
	ids, cursors := map[string]bool{}, map[string]bool{}
	for range maxPages {
		page, err := getEnvelope[Transaction](ctx, c, tokens, path+"?"+query.Encode())
		if err != nil {
			return nil, err
		}
		if page.Cursor == nil {
			return nil, ErrBadAnswer
		}
		for _, line := range *page.Items {
			switch {
			case !ValidAccountID(line.ID) || (line.EarlierID != "" && !ValidAccountID(line.EarlierID)):
				return nil, ErrBadAnswer
			case line.Date.IsZero() || line.Amount == nil:
				return nil, fmt.Errorf("%w: %w", ErrBadAnswer, errIncomplete)
			case ids[line.ID]:
				return nil, fmt.Errorf("%w: %w", ErrBadAnswer, errRepeated)
			}
			ids[line.ID] = true
		}
		all = append(all, *page.Items...)
		next := page.Cursor.Next
		if next == "" {
			return all, nil
		}
		if cursors[next] {
			return nil, fmt.Errorf("%w: %w", ErrBadAnswer, errRepeated)
		}
		cursors[next] = true
		query.Set("cursor", next)
	}
	return nil, fmt.Errorf("%w: %w", ErrBadAnswer, errEndless)
}

func (c *Client) Pending(ctx context.Context, tokens Tokens, account string) ([]Transaction, error) {
	path, err := accountPath(account, "/transactions/pending")
	if err != nil {
		return nil, err
	}
	lines, err := getItems[Transaction](ctx, c, tokens, path)
	if err != nil {
		return nil, err
	}
	for _, line := range lines {
		if line.Date.IsZero() || line.Amount == nil {
			return nil, fmt.Errorf("%w: %w", ErrBadAnswer, errIncomplete)
		}
	}
	return lines, nil
}

func accountPath(account, rest string) (string, error) {
	if !ValidAccountID(account) {
		return "", ErrBadAnswer
	}
	return "/accounts/" + account + rest, nil
}
