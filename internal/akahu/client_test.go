package akahu

import (
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

type answer struct {
	status     int
	retryAfter string
	body       string
	err        error
	broken     error
}

type service struct {
	answers  []answer
	requests []*http.Request
	waits    []time.Duration
	waitErr  error
}

func (s *service) Do(request *http.Request) (*http.Response, error) {
	s.requests = append(s.requests, request)
	next := s.answers[min(len(s.requests), len(s.answers))-1]
	if next.err != nil {
		return nil, next.err
	}
	header := http.Header{}
	var body io.Reader = strings.NewReader(next.body)
	if next.broken != nil {
		body = io.MultiReader(body, iotest.ErrReader(next.broken))
	}
	header.Set("Retry-After", next.retryAfter)
	return &http.Response{StatusCode: next.status, Header: header, Body: io.NopCloser(body)}, nil
}

func (s *service) Wait(_ context.Context, duration time.Duration) error {
	s.waits = append(s.waits, duration)
	return s.waitErr
}

func tokens(t *testing.T) Tokens {
	t.Helper()
	made, err := NewTokens("marker-app", "marker-user")
	if err != nil {
		t.Fatal(err)
	}
	return made
}

const oneAccount = `{"success": true, "items": [{"_id": "acc_1", "name": "Everyday", "formatted_account": "99-0000-0000000-00",
 "type": "CHECKING", "status": "ACTIVE", "balance": {"currency": "NZD", "current": 12.5}, "other": 1}]}`

func TestAccountsSendsTheTokensToTheServiceOnly(t *testing.T) {
	fake := &service{answers: []answer{{status: 200, body: oneAccount}}}

	accounts, err := NewClient(fake, fake).Accounts(t.Context(), tokens(t))

	if err != nil || len(accounts) != 1 || accounts[0].ID != "acc_1" || accounts[0].Balance.Currency != "NZD" {
		t.Fatalf("accounts %v, error %v", accounts, err)
	}
	request := fake.requests[0]
	if request.URL.String() != "https://api.akahu.io/v1/accounts" ||
		request.Header.Get("Authorization") != "Bearer marker-user" || request.Header.Get("X-Akahu-Id") != "marker-app" {
		t.Errorf("request %s with %v", request.URL, request.Header)
	}
}

func TestAccountsFailures(t *testing.T) {
	cases := map[string]struct {
		answer answer
		want   error
	}{
		"unauthorised": {answer{status: 401}, ErrReconnect},
		"forbidden":    {answer{status: 403}, ErrReconnect},
		"server error": {answer{status: 502}, StatusError(502)},
		"redirect":     {answer{status: 302}, StatusError(302)},
		"unreachable":  {answer{err: errors.New("marker-user")}, ErrUnreachable},
		"not JSON":     {answer{status: 200, body: "<html>"}, ErrBadAnswer},
		"no success":   {answer{status: 200, body: `{"success": false, "items": []}`}, ErrBadAnswer},
		"null items":   {answer{status: 200, body: `{"success": true, "items": null}`}, ErrBadAnswer},
		"no items":     {answer{status: 200, body: `{"success": true}`}, ErrBadAnswer},
		"cut off":      {answer{status: 200, body: `{"success": true, "items": []}`, broken: io.ErrUnexpectedEOF}, ErrUnreachable},
		"timed out":    {answer{err: context.DeadlineExceeded}, ErrUnreachable},
		"empty id":     {answer{status: 200, body: `{"success": true, "items": [{"_id": ""}]}`}, ErrBadAnswer},
		"no id":        {answer{status: 200, body: `{"success": true, "items": [{}]}`}, ErrBadAnswer},
		"long id": {answer{status: 200, body: `{"success": true, "items": [{"_id": "` + strings.Repeat("a", 129) + `"}]}`},
			ErrBadAnswer},
		"unusable id":  {answer{status: 200, body: `{"success": true, "items": [{"_id": "a/b"}]}`}, ErrBadAnswer},
		"unusable old": {answer{status: 200, body: `{"success": true, "items": [{"_id": "a", "_migrated": " "}]}`}, ErrBadAnswer},
		"twice a name": {answer{status: 200, body: `{"success": true, "success": true, "items": []}`}, ErrBadAnswer},
		"too long": {answer{status: 200, body: `{"success": true, "items": []}` + strings.Repeat(" ", maxAnswerBytes)},
			ErrBadAnswer},
		"untrusted":  {answer{err: &tls.CertificateVerificationError{Err: errors.New("x")}}, ErrUntrusted},
		"unresolved": {answer{err: &net.DNSError{Err: "no such host"}}, ErrUnresolved},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &service{answers: []answer{test.answer}}

			_, err := NewClient(fake, fake).Accounts(t.Context(), tokens(t))

			if !errors.Is(err, test.want) {
				t.Fatalf("error %v, want %v", err, test.want)
			}
			if len(fake.requests) != 1 || len(fake.waits) != 0 {
				t.Errorf("%d requests and waits %v after one failure", len(fake.requests), fake.waits)
			}
			if strings.Contains(err.Error(), "marker-") {
				t.Errorf("the error holds a token: %v", err)
			}
		})
	}
}

func TestAccountsWaitsWhileTheRateIsLimited(t *testing.T) {
	limited := answer{status: 429}
	cases := map[string]struct {
		answers []answer
		waitErr error
		want    error
		waits   []time.Duration
	}{
		"then answered": {[]answer{limited, {status: 429, retryAfter: "7"}, {status: 200, body: oneAccount}}, nil, nil,
			[]time.Duration{time.Second, 7 * time.Second}},
		"three times": {[]answer{limited}, nil, ErrRateLimited,
			[]time.Duration{time.Second, 2 * time.Second, 4 * time.Second}},
		"a minute": {[]answer{{status: 429, retryAfter: "60"}, {status: 200, body: oneAccount}}, nil, nil,
			[]time.Duration{time.Minute}},
		"unusable headers": {[]answer{{status: 429, retryAfter: "0"}, {status: 429, retryAfter: "-1"},
			{status: 429, retryAfter: "Fri, 25 Dec 2026 00:00:00 GMT"}, {status: 200, body: oneAccount}}, nil, nil,
			[]time.Duration{time.Second, 2 * time.Second, 4 * time.Second}},
		"over a minute": {[]answer{{status: 429, retryAfter: "61"}}, nil, ErrRateLimited, nil},
		"huge header":   {[]answer{{status: 429, retryAfter: "999999999999"}}, nil, ErrRateLimited, nil},
		"run ended": {[]answer{limited}, context.DeadlineExceeded, context.DeadlineExceeded,
			[]time.Duration{time.Second}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &service{answers: test.answers, waitErr: test.waitErr}

			_, err := NewClient(fake, fake).Accounts(t.Context(), tokens(t))

			if !errors.Is(err, test.want) || !slices.Equal(fake.waits, test.waits) {
				t.Errorf("error %v after waits %v", err, fake.waits)
			}
		})
	}
}

func TestAccountsReadsUpToItsBounds(t *testing.T) {
	body := `{"success": true, "items": [{"_id": "` + strings.Repeat("a", 128) + `"}]}`
	body += strings.Repeat(" ", maxAnswerBytes-len(body))
	fake := &service{answers: []answer{{status: 200, body: body}}}

	accounts, err := NewClient(fake, fake).Accounts(t.Context(), tokens(t))

	if err != nil || len(accounts) != 1 {
		t.Errorf("%d accounts, error %v", len(accounts), err)
	}
}

func TestNewTokensTakesTheLongestAllowed(t *testing.T) {
	if _, err := NewTokens(strings.Repeat("a", maxTokenLength), "u"); err != nil {
		t.Error(err)
	}
}

func TestARequestIsBoundInTime(t *testing.T) {
	fake := &service{answers: []answer{{status: 200, body: `{"success": true, "items": []}`}}}

	if _, err := NewClient(fake, fake).Accounts(t.Context(), tokens(t)); err != nil {
		t.Fatal(err)
	}

	deadline, bound := fake.requests[0].Context().Deadline()
	if !bound || time.Until(deadline) > 30*time.Second {
		t.Errorf("deadline %v, bound %v", deadline, bound)
	}
}

func TestHTTPClientKeepsTheStandardTransport(t *testing.T) {
	if transport := NewHTTPClient().Transport; transport != nil {
		t.Errorf("transport %#v, so the standard verification of certificates may be changed", transport)
	}
}

func TestAccountsNamesTheEndOfTheRun(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	fake := &service{answers: []answer{{err: context.Canceled}}}

	_, err := NewClient(fake, fake).Accounts(ctx, tokens(t))

	if !errors.Is(err, ErrUnreachable) || !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (send transport) RoundTrip(request *http.Request) (*http.Response, error) {
	return send(request)
}

func TestHTTPClientFollowsNoRedirect(t *testing.T) {
	var hosts []string
	client := NewHTTPClient()
	client.Transport = transport(func(request *http.Request) (*http.Response, error) {
		hosts = append(hosts, request.URL.Host)
		header := http.Header{"Location": {"https://elsewhere.invalid/"}}
		return &http.Response{StatusCode: 302, Header: header, Body: http.NoBody, Request: request}, nil
	})

	_, err := NewClient(client, &service{}).Accounts(t.Context(), tokens(t))

	if !errors.Is(err, StatusError(302)) || !slices.Equal(hosts, []string{"api.akahu.io"}) {
		t.Errorf("error %v after requests to %v", err, hosts)
	}
}

func TestTokensDoNotShow(t *testing.T) {
	made := tokens(t)
	encoded, encodeErr := json.Marshal(made)

	shown := fmt.Sprintf("%v %+v %#v %s %q %x %v", made, made, &made, made, made, made, []Tokens{made}) + string(encoded) + fmt.Sprint(encodeErr)

	if strings.Contains(shown, "marker") || strings.Contains(shown, "6d61726b6572") {
		t.Errorf("shown: %s", shown)
	}
}

func TestNewTokensRefuses(t *testing.T) {
	for _, value := range []string{"", "two words", "line\nbreak", "é", strings.Repeat("a", maxTokenLength+1)} {
		_, appErr := NewTokens(value, "fine")
		_, userErr := NewTokens("fine", value)

		if appErr == nil || userErr == nil {
			t.Errorf("%q is taken as a token", value)
		}
	}
}
