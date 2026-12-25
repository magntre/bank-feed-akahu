package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	platformv1 "github.com/magntre/core/gen/magntre/platform/v1"
	"google.golang.org/grpc"
)

type registryService interface {
	List(ctx context.Context, in *platformv1.ListRequest, options ...grpc.CallOption) (*platformv1.ListResponse, error)
}

type waiter interface {
	Wait(ctx context.Context, delay time.Duration) error
}

func TargetAddress(ctx context.Context, registry registryService, waiter waiter, name string) (string, error) {
	failed := fmt.Sprintf("platform: no address of %q from the core", name)
	var answer *platformv1.ListResponse
	err := retrying(ctx, waiter, func() (err error) {
		bounded, cancel := context.WithTimeout(ctx, attemptTimeout)
		defer cancel()
		answer, err = registry.List(bounded, &platformv1.ListRequest{})
		return err
	})
	if err != nil {
		return "", fmt.Errorf("%s: %w", failed, err)
	}
	targets := answer.GetTargets()
	position := slices.IndexFunc(targets, func(target *platformv1.Target) bool { return target.GetName() == name })
	if position < 0 {
		return "", errors.New(failed + ": it grants this caller nothing there")
	}
	return targets[position].GetAddress(), nil
}
