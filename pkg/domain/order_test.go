package domain

import (
	"errors"
	"testing"
	"time"
)

func TestOrderStateMachine(t *testing.T) {
	now := time.Now().UTC()

	validCases := []struct {
		from OrderStatus
		to   OrderStatus
	}{
		{OrderStatusCreated, OrderStatusPending},
		{OrderStatusPending, OrderStatusPending}, // switch chain/asset
		{OrderStatusPending, OrderStatusDetected},
		{OrderStatusDetected, OrderStatusConfirming},
		{OrderStatusDetected, OrderStatusPending},   // reorg rollback
		{OrderStatusConfirming, OrderStatusPending}, // reorg rollback
		{OrderStatusConfirming, OrderStatusPaid},
		{OrderStatusConfirming, OrderStatusUnderpaid},
		{OrderStatusUnderpaid, OrderStatusPaid},
		{OrderStatusExpired, OrderStatusPaid}, // late payment / manual bind
	}

	for _, tc := range validCases {
		o := &Order{Status: tc.from}
		if err := o.Transition(tc.to, now); err != nil {
			t.Errorf("expected %s -> %s to succeed, got %v", tc.from, tc.to, err)
		}
		if o.Status != tc.to {
			t.Errorf("expected status %s, got %s", tc.to, o.Status)
		}
	}

	invalidCases := []struct {
		from OrderStatus
		to   OrderStatus
	}{
		{OrderStatusCreated, OrderStatusPaid},
		{OrderStatusPaid, OrderStatusPending},
		{OrderStatusPaid, OrderStatusExpired},
		{OrderStatusCancelled, OrderStatusPending},
		{OrderStatusOverpaid, OrderStatusPaid},
		{OrderStatusExpired, OrderStatusPending},
	}

	for _, tc := range invalidCases {
		o := &Order{Status: tc.from}
		err := o.Transition(tc.to, now)
		if !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("expected ErrInvalidTransition for %s -> %s, got %v", tc.from, tc.to, err)
		}
	}
}

func TestValidateTolerance(t *testing.T) {
	if err := ValidateTolerance(AddressModeFingerprint, 0); err != nil {
		t.Fatalf("expected 0 tolerance in fingerprint mode to pass, got %v", err)
	}
	if err := ValidateTolerance(AddressModeFingerprint, 50); !errors.Is(err, ErrToleranceNotAllowed) {
		t.Fatalf("expected ErrToleranceNotAllowed in fingerprint mode, got %v", err)
	}
	if err := ValidateTolerance(AddressModeXPub, 50); err != nil {
		t.Fatalf("expected 50 bps tolerance in xpub mode to pass, got %v", err)
	}
}
