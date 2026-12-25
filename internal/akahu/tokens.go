package akahu

import (
	"errors"
	"fmt"
	"strings"
)

const maxTokenLength = 4096

type Tokens struct {
	app  string
	user string
}

func NewTokens(app, user string) (Tokens, error) {
	if !isToken(app) {
		return Tokens{}, errors.New("the app token is not one line of printable ASCII")
	}
	if !isToken(user) {
		return Tokens{}, errors.New("the user token is not one line of printable ASCII")
	}
	return Tokens{app: app, user: user}, nil
}

func isToken(value string) bool {
	return value != "" && len(value) <= maxTokenLength &&
		!strings.ContainsFunc(value, func(r rune) bool { return r <= ' ' || r > '~' })
}

func (Tokens) Format(state fmt.State, _ rune) {
	_, _ = state.Write([]byte("tokens(redacted)"))
}
