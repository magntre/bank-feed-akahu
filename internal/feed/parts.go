package feed

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	maxLines    = 1000
	maxPending  = 500
	maxIDLength = 128
)

func Parts(statement Statement) ([]Statement, error) {
	lines, err := settledToSend(statement.Lines)
	if err != nil {
		return nil, err
	}
	var parts []Statement
	from, start := statement.From, 0
	for len(lines)-start > maxLines {
		end := start + maxLines
		for end > start && lines[end-1].Date == lines[end].Date {
			end--
		}
		if end == start {
			return nil, fmt.Errorf("feed: %s holds more than %d lines", lines[start].Date, maxLines)
		}
		next, err := time.Parse(time.DateOnly, lines[end].Date)
		if err != nil {
			return nil, errors.New("feed: a line has no date")
		}
		to := next.AddDate(0, 0, -1).Format(time.DateOnly)
		parts = append(parts, Statement{From: from, To: to, Lines: lines[start:end]})
		from, start = lines[end].Date, end
	}
	pending := slices.DeleteFunc(slices.Clone(statement.Pending), isZero)
	pending = pending[:min(len(pending), maxPending)]
	for i := range pending {
		pending[i].Description = clean(pending[i].Description)
	}
	return append(parts, Statement{
		From: from, To: statement.To, Lines: lines[start:], Pending: pending, Balance: statement.Balance,
	}), nil
}

func settledToSend(read []Line) ([]Line, error) {
	lines := slices.DeleteFunc(slices.Clone(read), isZero)
	for i, line := range lines {
		if !isID(line.ID) || (line.PreviousID != "" && !isID(line.PreviousID)) {
			return nil, fmt.Errorf("feed: a line of %s has an id that cannot be sent", line.Date)
		}
		lines[i].Description = clean(line.Description)
	}
	return lines, nil
}

func isZero(line Line) bool { return line.Amount == 0 }

func isID(value string) bool {
	return value != "" && len(value) <= maxIDLength &&
		!strings.ContainsFunc(value, func(r rune) bool { return r < ' ' || r > '~' })
}

func clean(description string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, description)
}
