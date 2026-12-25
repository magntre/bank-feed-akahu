package money

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var ErrInexact = errors.New("an amount is not a number that can be held exactly in cents")

var number = regexp.MustCompile(`^(-?)(0|[1-9][0-9]*)(?:\.([0-9]+))?$`)

type Amount int64

func Parse(text string) (Amount, error) {
	parts := number.FindStringSubmatch(text)
	if parts == nil {
		return 0, ErrInexact
	}
	decimals := strings.TrimRight(parts[3], "0")
	if len(decimals) > 2 {
		return 0, ErrInexact
	}
	cents, err := strconv.ParseInt(parts[1]+parts[2]+decimals+strings.Repeat("0", 2-len(decimals)), 10, 64)
	if err != nil {
		return 0, ErrInexact
	}
	return Amount(cents), nil
}

func (a *Amount) UnmarshalJSON(text []byte) error {
	parsed, err := Parse(string(text))
	if err != nil {
		return err
	}
	*a = parsed
	return nil
}

func (a Amount) String() string {
	sign, size := "", uint64(a)
	if a < 0 {
		sign, size = "-", -size
	}
	return fmt.Sprintf("%s%d.%02d", sign, size/100, size%100)
}
