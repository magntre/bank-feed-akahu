package platform

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	platformv1 "github.com/magntre/core/gen/magntre/platform/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	renewBelow     = 30 * time.Second
	attemptTimeout = 10 * time.Second
	firstCeiling   = 2 * time.Second
	lastCeiling    = 30 * time.Second
)

type Token struct{ value *string }

func (Token) Format(state fmt.State, _ rune) {
	_, _ = state.Write([]byte("token(redacted)"))
}

type Request struct {
	Target  string
	Tenant  string
	Methods []string
}

type tokenService interface {
	Mint(ctx context.Context, in *platformv1.MintRequest, options ...grpc.CallOption) (*platformv1.MintResponse, error)
}

type clock interface {
	Now() time.Time
	Wait(ctx context.Context, delay time.Duration) error
}

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

func (SystemClock) Wait(ctx context.Context, delay time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
		return nil
	}
}

type minted struct {
	token   Token
	expires time.Time
}

type Minter struct {
	core  tokenService
	clock clock
	mutex sync.Mutex
	cache map[string]minted
}

func NewMinter(core tokenService, clock clock) *Minter {
	return &Minter{core: core, clock: clock, cache: map[string]minted{}}
}

func (m *Minter) Token(ctx context.Context, request Request) (Token, error) {
	key := fmt.Sprintf("%q %q %q", request.Target, request.Tenant, request.Methods)
	if held, found := m.held(key); found && held.expires.Sub(m.clock.Now()) >= renewBelow {
		return held.token, nil
	}
	failed := fmt.Sprintf("platform: no token of the core for target %q and tenant %q", request.Target, request.Tenant)
	var sent time.Time
	var answer *platformv1.MintResponse
	err := retrying(ctx, m.clock, func() (err error) {
		sent = m.clock.Now()
		answer, err = m.mint(ctx, request)
		return err
	})
	if err != nil {
		return Token{}, fmt.Errorf("%s: %w", failed, err)
	}
	if answer.GetToken() == "" {
		return Token{}, errors.New(failed + ": the answer holds none")
	}
	made := minted{Token{new(answer.GetToken())}, sent.Add(time.Duration(answer.GetExpiresIn()) * time.Second)}
	m.keep(key, made)
	return made.token, nil
}

func retrying(ctx context.Context, waiter waiter, attempt func() error) error {
	ceiling := firstCeiling
	for {
		err := attempt()
		if err == nil || !retried(status.Code(err)) {
			return err
		}
		if ended := waiter.Wait(ctx, ceiling/2+rand.N(ceiling/2)); ended != nil {
			return errors.Join(err, ended)
		}
		ceiling = min(2*ceiling, lastCeiling)
	}
}

func (m *Minter) held(key string) (minted, bool) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	held, found := m.cache[key]
	return held, found
}

func (m *Minter) keep(key string, made minted) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.cache[key] = made
}

func (m *Minter) mint(ctx context.Context, request Request) (*platformv1.MintResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()
	return m.core.Mint(ctx, &platformv1.MintRequest{Target: request.Target, Tenant: request.Tenant, Methods: request.Methods})
}

func retried(code codes.Code) bool {
	return code == codes.Unavailable || code == codes.DeadlineExceeded || code == codes.Internal
}
