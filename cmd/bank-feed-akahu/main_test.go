package main

import (
	"strings"
	"testing"
)

func TestRunPrintsUsageAndRefuses(t *testing.T) {
	var stderr strings.Builder

	status := run(&stderr)

	if status != 2 || !strings.HasPrefix(stderr.String(), "usage: bank-feed-akahu") {
		t.Errorf("status %d with %q", status, stderr.String())
	}
}
