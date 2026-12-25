package feed

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/magntre/bank-feed-akahu/internal/money"
)

func on(date string, count int) []Line {
	lines := make([]Line, count)
	for i := range lines {
		lines[i] = Line{ID: date + "-" + strconv.Itoa(i), Date: date, Amount: 1}
	}
	return lines
}

func TestPartsSplitByWholeDaysAndCoverEveryDate(t *testing.T) {
	balance := new(money.Amount(5))
	statement := Statement{From: "2026-03-01", To: "2026-03-31", Balance: balance, Pending: on("2026-03-31", 1),
		Lines: slices.Concat(on("2026-03-02", 600), on("2026-03-05", 400), on("2026-03-09", 1), on("2026-03-10", 1000))}

	parts, err := Parts(statement)

	if err != nil || len(parts) != 3 {
		t.Fatalf("%d parts, error %v", len(parts), err)
	}
	for i, want := range []struct {
		from, to string
		lines    int
		last     bool
	}{
		{"2026-03-01", "2026-03-08", 1000, false},
		{"2026-03-09", "2026-03-09", 1, false},
		{"2026-03-10", "2026-03-31", 1000, true},
	} {
		part := parts[i]
		if part.From != want.from || part.To != want.to || len(part.Lines) != want.lines ||
			(len(part.Pending) == 1) != want.last || (part.Balance == balance) != want.last {
			t.Errorf("part %d is %s to %s with %d lines, %d pending, balance %v",
				i, part.From, part.To, len(part.Lines), len(part.Pending), part.Balance)
		}
	}
}

func TestADayTooLargeToSendFails(t *testing.T) {
	for _, lines := range [][]Line{on("2026-03-02", 1001), slices.Concat(on("2026-03-01", 1), on("2026-03-02", 1001))} {
		parts, err := Parts(Statement{From: "2026-03-01", To: "2026-03-02", Lines: lines})

		if err == nil || parts != nil {
			t.Errorf("%d parts, error %v", len(parts), err)
		}
	}
}

func TestPartsSendWhatTheContractTakes(t *testing.T) {
	read := Statement{From: "2026-03-01", To: "2026-03-01",
		Lines: []Line{
			{ID: "a", Amount: 1, Description: "one\ttwo\nthree\u0085four ā"},
			{ID: "not sent \u00e9", Amount: 0},
		},
		Pending: append(on("2026-03-01", 501), Line{Amount: 0}),
	}
	read.Lines = append(read.Lines, Line{ID: strings.Repeat("~", 128), PreviousID: " ", Amount: -1})
	read.Pending[0].Description = "a\rb"
	settled, pending := slices.Clone(read.Lines), slices.Clone(read.Pending)

	parts, err := Parts(read)

	if err != nil || len(parts) != 1 || len(parts[0].Lines) != 2 || len(parts[0].Pending) != 500 {
		t.Fatalf("parts %+v, error %v", parts, err)
	}
	if got := parts[0].Lines[0].Description; got != "one two three four ā" {
		t.Errorf("description %q", got)
	}
	if got := parts[0].Pending[0].Description; got != "a b" {
		t.Errorf("pending %q", got)
	}
	if !slices.Equal(read.Lines, settled) || !slices.Equal(read.Pending, pending) {
		t.Error("the statement that was given is changed")
	}
}

func TestAStatementThatFitsIsNotSplit(t *testing.T) {
	for _, lines := range [][]Line{nil, on("2026-03-02", 1000)} {
		parts, err := Parts(Statement{From: "2026-03-01", To: "2026-03-30", Lines: lines})

		if err != nil || len(parts) != 1 || parts[0].From != "2026-03-01" || parts[0].To != "2026-03-30" ||
			len(parts[0].Lines) != len(lines) {
			t.Errorf("%d lines give %d parts, error %v", len(lines), len(parts), err)
		}
	}
}

func TestAnIdThatCannotBeSentFailsTheStatement(t *testing.T) {
	for _, line := range []Line{
		{Amount: 1},
		{ID: strings.Repeat("a", 129), Amount: 1},
		{ID: "a\n", Amount: 1},
		{ID: "a", PreviousID: "é", Amount: 1},
	} {
		if _, err := Parts(Statement{Lines: []Line{line}}); err == nil {
			t.Errorf("%q with previous %q is taken", line.ID, line.PreviousID)
		}
	}
}
