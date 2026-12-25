package platform

import (
	"context"
	"strings"
	"testing"
	"time"

	platformv1 "github.com/magntre/core/gen/magntre/platform/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type listing struct {
	failures []codes.Code
	calls    int
}

func (r *listing) List(context.Context, *platformv1.ListRequest, ...grpc.CallOption) (*platformv1.ListResponse, error) {
	r.calls++
	if len(r.failures) >= r.calls {
		return nil, status.Error(r.failures[r.calls-1], "no")
	}
	return &platformv1.ListResponse{Targets: []*platformv1.Target{
		{Name: "other", Address: "other:1"}, {Name: "wanted", Address: "wanted:2"},
	}}, nil
}

type patience struct {
	ended error
	waits int
}

func (p *patience) Wait(context.Context, time.Duration) error {
	p.waits++
	return p.ended
}

func TestTargetAddress(t *testing.T) {
	cases := map[string]struct {
		name     string
		failures []codes.Code
		ended    error
		address  string
		problem  string
		calls    int
	}{
		"found":         {name: "wanted", address: "wanted:2", calls: 1},
		"not granted":   {name: "missing", problem: "grants this caller nothing", calls: 1},
		"core is away":  {name: "wanted", failures: []codes.Code{codes.Unavailable, codes.Internal}, address: "wanted:2", calls: 3},
		"refused":       {name: "wanted", failures: []codes.Code{codes.Unauthenticated}, problem: "Unauthenticated", calls: 1},
		"the run ended": {name: "wanted", failures: []codes.Code{codes.Unavailable}, ended: context.Canceled, problem: "canceled", calls: 1},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			core := &listing{failures: test.failures}

			address, err := TargetAddress(t.Context(), core, &patience{ended: test.ended}, test.name)

			if address != test.address || core.calls != test.calls ||
				(err == nil) != (test.problem == "") || (err != nil && !strings.Contains(err.Error(), test.problem)) {
				t.Errorf("%q after %d calls, %v", address, core.calls, err)
			}
		})
	}
}
