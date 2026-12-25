package platform

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	platformv1 "github.com/magntre/core/gen/magntre/platform/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type core struct {
	failures []codes.Code
	requests []*platformv1.MintRequest
	empty    bool
}

func (c *core) Mint(ctx context.Context, request *platformv1.MintRequest, _ ...grpc.CallOption) (*platformv1.MintResponse, error) {
	c.requests = append(c.requests, request)
	if deadline, bounded := ctx.Deadline(); !bounded || time.Until(deadline) > 10*time.Second {
		return nil, status.Error(codes.FailedPrecondition, "the attempt has no timeout of its own")
	}
	if len(c.failures) > 0 {
		code := c.failures[0]
		c.failures = c.failures[1:]
		return nil, status.Error(code, "no")
	}
	if c.empty {
		return &platformv1.MintResponse{ExpiresIn: 60}, nil
	}
	return &platformv1.MintResponse{Token: strconv.Itoa(len(c.requests)), ExpiresIn: 60}, nil
}

type fakeClock struct {
	now   time.Time
	waits []time.Duration
	limit int
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) Wait(_ context.Context, delay time.Duration) error {
	if c.limit > 0 && len(c.waits) == c.limit {
		return context.DeadlineExceeded
	}
	c.waits = append(c.waits, delay)
	c.now = c.now.Add(delay)
	return nil
}

func request() Request {
	return Request{Target: "target", Tenant: "tenant", Methods: []string{"/a.B/C"}}
}

func TestATokenIsKeptUntilThirtySecondsRemain(t *testing.T) {
	service, clock := &core{}, &fakeClock{}
	minter := NewMinter(service, clock)
	tenant, target, methods := request(), request(), request()
	tenant.Tenant, target.Target, methods.Methods = "another", "another", []string{"/a.B/D"}

	for _, step := range []struct {
		later   time.Duration
		request Request
		mints   int
	}{
		{0, request(), 1},
		{30 * time.Second, request(), 1},
		{time.Second, request(), 2},
		{0, tenant, 3},
		{0, target, 4},
		{0, methods, 5},
	} {
		clock.now = clock.now.Add(step.later)

		token, err := minter.Token(t.Context(), step.request)

		if err != nil || *token.value != strconv.Itoa(step.mints) || len(service.requests) != step.mints {
			t.Fatalf("after %v: %d mints, error %v", step.later, len(service.requests), err)
		}
	}
	sent := service.requests[0]
	if sent.GetTarget() != "target" || sent.GetTenant() != "tenant" || !slices.Equal(sent.GetMethods(), []string{"/a.B/C"}) {
		t.Errorf("sent %v", sent)
	}
}

func TestPassingFailuresAreRetriedWithGrowingWaits(t *testing.T) {
	service := &core{failures: []codes.Code{codes.Unavailable, codes.DeadlineExceeded, codes.Internal,
		codes.Unavailable, codes.Unavailable, codes.Unavailable}}
	clock := &fakeClock{}

	_, err := NewMinter(service, clock).Token(t.Context(), request())

	if err != nil || len(clock.waits) != 6 {
		t.Fatalf("waits %v, error %v", clock.waits, err)
	}
	for i, ceiling := range []time.Duration{2, 4, 8, 16, 30, 30} {
		if wait := clock.waits[i]; wait < ceiling*time.Second/2 || wait >= ceiling*time.Second {
			t.Errorf("wait %d is %v", i, wait)
		}
	}
}

func TestRetryingEndsWithTheRun(t *testing.T) {
	service := &core{failures: []codes.Code{codes.Unavailable, codes.Unavailable}}

	_, err := NewMinter(service, &fakeClock{limit: 1}).Token(t.Context(), request())

	if !errors.Is(err, context.DeadlineExceeded) || len(service.requests) != 2 {
		t.Errorf("%d mints, error %v", len(service.requests), err)
	}
}

func TestARefusalIsNotRetried(t *testing.T) {
	for _, code := range []codes.Code{codes.PermissionDenied, codes.InvalidArgument, codes.Unauthenticated, codes.ResourceExhausted} {
		service, clock := &core{failures: []codes.Code{code}}, &fakeClock{}

		_, err := NewMinter(service, clock).Token(t.Context(), request())

		if status.Code(err) != code || !strings.Contains(err.Error(), `target "target" and tenant "tenant"`) || len(clock.waits) != 0 || len(service.requests) != 1 {
			t.Errorf("%v: waits %v, error %v", code, clock.waits, err)
		}
	}
}

func TestAnAnswerWithoutATokenIsRefused(t *testing.T) {
	service := &core{empty: true}
	minter := NewMinter(service, &fakeClock{})

	for range 2 {
		if _, err := minter.Token(t.Context(), request()); err == nil {
			t.Error("an empty token is taken")
		}
	}

	if len(service.requests) != 2 {
		t.Errorf("%d mints", len(service.requests))
	}
}

type stuckCore struct{ entered, release chan struct{} }

func (c stuckCore) Mint(_ context.Context, request *platformv1.MintRequest, _ ...grpc.CallOption) (*platformv1.MintResponse, error) {
	if request.GetTarget() == "stuck" {
		close(c.entered)
		<-c.release
	}
	return &platformv1.MintResponse{Token: "1", ExpiresIn: 60}, nil
}

func TestOneMintDoesNotHoldUpAnother(t *testing.T) {
	service := stuckCore{make(chan struct{}), make(chan struct{})}
	minter := NewMinter(service, &fakeClock{})
	ended := make(chan error)
	go func() {
		_, err := minter.Token(t.Context(), Request{Target: "stuck"})
		ended <- err
	}()
	<-service.entered

	_, err := minter.Token(t.Context(), request())

	close(service.release)
	if other := <-ended; err != nil || other != nil {
		t.Errorf("errors %v and %v", err, other)
	}
}

func TestTheSystemClockStopsWaitingWithTheRun(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := (SystemClock{}).Wait(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
	if err := (SystemClock{}).Wait(t.Context(), 0); err != nil {
		t.Errorf("error %v", err)
	}
}
