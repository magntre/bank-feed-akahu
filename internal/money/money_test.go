package money

import (
	"encoding/json/v2"
	"errors"
	"testing"
)

func TestParseHoldsCentsExactly(t *testing.T) {
	cases := map[string]struct {
		cents Amount
		shown string
	}{
		"0":                     {0, "0.00"},
		"-0":                    {0, "0.00"},
		"-0.50":                 {-50, "-0.50"},
		"-5.5":                  {-550, "-5.50"},
		"12":                    {1200, "12.00"},
		"1.2300":                {123, "1.23"},
		"0.07":                  {7, "0.07"},
		"92233720368547758.07":  {9223372036854775807, "92233720368547758.07"},
		"-92233720368547758.08": {-9223372036854775808, "-92233720368547758.08"},
	}
	for text, want := range cases {
		got, err := Parse(text)

		if err != nil || got != want.cents || got.String() != want.shown {
			t.Errorf("Parse(%q) = %d %q, %v", text, got, got, err)
		}
	}
}

func TestParseRefusesWhatItCannotHold(t *testing.T) {
	for _, text := range []string{
		"", "1.234", "0.001", "1e2", "1E-2", "+1", "01", ".5", "5.", `"1.00"`, "NaN",
		"92233720368547758.08", "-92233720368547758.09",
	} {
		if got, err := Parse(text); !errors.Is(err, ErrInexact) {
			t.Errorf("Parse(%q) = %d, %v", text, got, err)
		}
	}
}

func TestAmountIsReadFromTheTextOfTheAnswer(t *testing.T) {
	var answer struct {
		Amount *Amount `json:"amount"`
	}

	err := json.Unmarshal([]byte(`{"amount": -90071992547409.93}`), &answer)

	if err != nil || answer.Amount == nil || *answer.Amount != -9007199254740993 {
		t.Errorf("amount %v, error %v", answer.Amount, err)
	}
	if err := json.Unmarshal([]byte(`{"amount": 1.005}`), &answer); !errors.Is(err, ErrInexact) {
		t.Errorf("error %v", err)
	}
}
