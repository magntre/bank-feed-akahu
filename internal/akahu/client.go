package akahu

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/money"
)

const (
	serviceURL     = "https://api.akahu.io/v1"
	requestTimeout = 30 * time.Second
	maxAnswerBytes = 8 << 20
	maxRetries     = 3
	firstWait      = time.Second
	longestWait    = time.Minute
)

var (
	ErrReconnect   = errors.New("the service refused the tokens: reconnect")
	ErrRateLimited = errors.New("the service keeps limiting the rate of requests: try again later")
	ErrBadAnswer   = errors.New("the answer of the service cannot be used")
	ErrUnreachable = errors.New("the service could not be reached")
	ErrUntrusted   = errors.New("its certificate is not trusted")
	ErrUnresolved  = errors.New("its name could not be resolved")
)

type StatusError int

func (status StatusError) Error() string {
	return "the service answered with status " + strconv.Itoa(int(status))
}

type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

type Waiter interface {
	Wait(context.Context, time.Duration) error
}

type Client struct {
	doer   Doer
	waiter Waiter
}

func NewClient(doer Doer, waiter Waiter) *Client {
	return &Client{doer: doer, waiter: waiter}
}

func NewHTTPClient(roots *x509.CertPool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots}
	return &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type envelope[T any] struct {
	Success bool    `json:"success"`
	Items   *[]T    `json:"items"`
	Cursor  *cursor `json:"cursor"`
}

func getItems[T any](ctx context.Context, client *Client, tokens Tokens, path string) ([]T, error) {
	answer, err := getEnvelope[T](ctx, client, tokens, path)
	if err != nil {
		return nil, err
	}
	return *answer.Items, nil
}

func getEnvelope[T any](ctx context.Context, client *Client, tokens Tokens, path string) (envelope[T], error) {
	var answer envelope[T]
	body, err := client.get(ctx, tokens, path)
	if err != nil {
		return answer, err
	}
	err = json.Unmarshal(body, &answer)
	if errors.Is(err, money.ErrInexact) {
		return answer, fmt.Errorf("%w: %w", ErrBadAnswer, money.ErrInexact)
	}
	if err != nil || !answer.Success || answer.Items == nil {
		return answer, ErrBadAnswer
	}
	return answer, nil
}

func (c *Client) get(ctx context.Context, tokens Tokens, path string) ([]byte, error) {
	wait := firstWait
	for retry := 0; ; retry++ {
		body, header, status, err := c.send(ctx, tokens, path)
		switch {
		case err != nil:
			return nil, err
		case status == http.StatusOK:
			return body, nil
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			return nil, ErrReconnect
		case status != http.StatusTooManyRequests:
			return nil, StatusError(status)
		case retry == maxRetries:
			return nil, ErrRateLimited
		}
		asked := retryAfter(header, wait)
		if asked > longestWait {
			return nil, ErrRateLimited
		}
		if err := c.waiter.Wait(ctx, asked); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrRateLimited, err)
		}
		wait *= 2
	}
}

func retryAfter(header http.Header, otherwise time.Duration) time.Duration {
	seconds, err := strconv.Atoi(header.Get("Retry-After"))
	if err != nil || seconds <= 0 {
		return otherwise
	}
	if seconds > int(longestWait/time.Second) {
		return longestWait + time.Second
	}
	return time.Duration(seconds) * time.Second
}

func (c *Client) send(ctx context.Context, tokens Tokens, path string) ([]byte, http.Header, int, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, serviceURL+path, nil)
	if err != nil {
		return nil, nil, 0, ErrUnreachable
	}
	request.Header.Set("Authorization", "Bearer "+tokens.user)
	request.Header.Set("X-Akahu-Id", tokens.app)

	response, err := c.doer.Do(request)
	if err != nil {
		return nil, nil, 0, unreachable(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(response.Body, maxAnswerBytes+1))
	if err != nil {
		return nil, nil, 0, unreachable(ctx, err)
	}
	if len(body) > maxAnswerBytes {
		return nil, nil, 0, ErrBadAnswer
	}
	return body, response.Header, response.StatusCode, nil
}

func unreachable(ctx context.Context, err error) error {
	if cause := ctx.Err(); cause != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, cause)
	}
	var untrusted *tls.CertificateVerificationError
	var unresolved *net.DNSError
	switch {
	case errors.As(err, &untrusted):
		return fmt.Errorf("%w: %w", ErrUnreachable, ErrUntrusted)
	case errors.As(err, &unresolved):
		return fmt.Errorf("%w: %w", ErrUnreachable, ErrUnresolved)
	}
	return ErrUnreachable
}
