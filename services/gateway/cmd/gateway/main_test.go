package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// The off-peak check runs two minutes after start and six hours after every
// stored verdict. After a page it could not read or a verdict it could not
// store, it retries in ten minutes, doubling up to six hours, and a stored
// verdict restores the six-hour period.
func TestDeepSeekOffPeakChecksBackOff(t *testing.T) {
	type result struct {
		stored bool
		err    error
	}
	down := errors.New("database down")
	results := []result{{false, nil}, {false, nil}, {false, down}, {false, nil}, {false, nil}, {false, nil}, {false, nil}, {false, nil}, {true, nil}, {true, nil}, {false, down}, {true, nil}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	check := func(work context.Context) (bool, error) {
		if deadline, ok := work.Deadline(); !ok || time.Until(deadline) > time.Minute {
			t.Errorf("check %d runs without its one-minute limit", calls)
		}
		r := results[calls]
		if calls++; calls == len(results) {
			cancel()
		}
		return r.stored, r.err
	}
	var waits []time.Duration
	wait := func(d time.Duration) <-chan time.Time {
		waits = append(waits, d)
		if ctx.Err() != nil {
			return nil
		}
		fired := make(chan time.Time, 1)
		fired <- time.Time{}
		return fired
	}
	deepSeekOffPeakChecks(ctx, check, wait)
	want := []time.Duration{2 * time.Minute,
		10 * time.Minute, 20 * time.Minute, 40 * time.Minute, 80 * time.Minute, 160 * time.Minute, 320 * time.Minute, 6 * time.Hour, 6 * time.Hour,
		6 * time.Hour, 6 * time.Hour, 10 * time.Minute, 6 * time.Hour}
	if calls != len(results) || !slices.Equal(waits, want) {
		t.Fatalf("%d checks, waits %v, want %v", calls, waits, want)
	}
}

// A cancelled context stops the checks while they wait.
func TestDeepSeekOffPeakChecksStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	deepSeekOffPeakChecks(ctx, func(context.Context) (bool, error) {
		t.Fatal("checked after the gateway stopped")
		return false, nil
	}, func(time.Duration) <-chan time.Time { return nil })
}
