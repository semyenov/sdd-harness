package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPublishBuiltinOpenVikingSkillsWaitsForHealth(t *testing.T) {
	healthCalls := 0
	publishCalls := 0

	err := publishBuiltinSkillsWithHealthGate(
		context.Background(),
		nil,
		func(context.Context) error {
			healthCalls++
			if healthCalls < 3 {
				return errors.New("openviking starting")
			}
			return nil
		},
		func(context.Context) error {
			publishCalls++
			return nil
		},
		1*time.Millisecond,
		5,
	)
	if err != nil {
		t.Fatalf("publishBuiltinSkillsWithHealthGate: %v", err)
	}
	if healthCalls != 3 {
		t.Fatalf("healthCalls = %d, want 3", healthCalls)
	}
	if publishCalls != 1 {
		t.Fatalf("publishCalls = %d, want 1 (must not call publishFn while health fails)", publishCalls)
	}
}
