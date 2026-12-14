package domain

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

type OrderStatus string

const (
	OrderStatusCreated    OrderStatus = "created"
	OrderStatusPending    OrderStatus = "pending"
	OrderStatusDetected   OrderStatus = "detected"
	OrderStatusConfirming OrderStatus = "confirming"
	OrderStatusPaid       OrderStatus = "paid"
	OrderStatusUnderpaid  OrderStatus = "underpaid"
	OrderStatusOverpaid   OrderStatus = "overpaid"
	OrderStatusExpired    OrderStatus = "expired"
	OrderStatusCancelled  OrderStatus = "cancelled"
)

type AddressMode string

const (
	AddressModeFingerprint AddressMode = "fingerprint"
	AddressModeXPub        AddressMode = "xpub"
)

type Order struct {
	ID                    string
	TenantID              string
	ProjectID             string
	MerchantOrderID       string
	IdempotencyKey        string
	CheckoutToken         string
	FiatCurrency          string
	FiatAmount            decimal.Decimal
	LockedRate            decimal.Decimal
	Chain                 string
	Asset                 string
	ReceiveAddress        string
	ExpectedAmount        decimal.Decimal
	PaidAmount            decimal.Decimal
	RequiredConfirmations int
	RedirectURL           string
	NotifyURL             string
	MetadataJSON          string
	Status                OrderStatus
	Version               int
	ExpiresAt             time.Time
	GraceUntil            time.Time
	PaidAt                *time.Time
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

var allowedTransitions = map[OrderStatus]map[OrderStatus]struct{}{
	OrderStatusCreated: {
		OrderStatusPending:   {},
		OrderStatusExpired:   {},
		OrderStatusCancelled: {},
	},
	OrderStatusPending: {
		OrderStatusPending:   {}, // allow switching chain/asset before any on-chain transfer
		OrderStatusDetected:  {},
		OrderStatusExpired:   {},
		OrderStatusCancelled: {},
	},
	OrderStatusDetected: {
		OrderStatusConfirming: {},
		OrderStatusPaid:       {},
		OrderStatusUnderpaid:  {},
		OrderStatusOverpaid:   {},
		OrderStatusPending:    {}, // reorg rollback
	},
	OrderStatusConfirming: {
		OrderStatusPaid:      {},
		OrderStatusUnderpaid: {},
		OrderStatusOverpaid:  {},
		OrderStatusPending:   {}, // reorg rollback
	},
	OrderStatusUnderpaid: {
		OrderStatusConfirming: {}, // top-up transfer detected and awaiting confirmations
		OrderStatusPaid:       {}, // manual confirm or top-up settled
		OrderStatusOverpaid:   {}, // top-up exceeds expected amount
		OrderStatusPending:    {}, // reorg rollback
		OrderStatusExpired:    {},
	},
	OrderStatusExpired: {
		OrderStatusPaid: {}, // grace-period late payment confirmation / manual bind
	},
	OrderStatusPaid:      {},
	OrderStatusOverpaid:  {},
	OrderStatusCancelled: {},
}

// CanTransition checks whether moving from one OrderStatus to another is valid.
func CanTransition(from, to OrderStatus) bool {
	targets, ok := allowedTransitions[from]
	if !ok {
		return false
	}
	_, allowed := targets[to]
	return allowed
}

// Transition validates and applies a status change to the order.
func (o *Order) Transition(to OrderStatus, now time.Time) error {
	if !CanTransition(o.Status, to) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, o.Status, to)
	}
	o.Status = to
	o.UpdatedAt = now
	if to == OrderStatusPaid || to == OrderStatusOverpaid {
		t := now
		o.PaidAt = &t
	}
	return nil
}

// IsTerminal returns true when the order can no longer change state automatically.
func (o *Order) IsTerminal() bool {
	return o.Status == OrderStatusPaid || o.Status == OrderStatusOverpaid || o.Status == OrderStatusCancelled
}

// ValidateTolerance enforces the v1.1 rule: fuzzy underpaid tolerance is forbidden in fingerprint mode.
func ValidateTolerance(mode AddressMode, toleranceBps int) error {
	if toleranceBps < 0 || toleranceBps > 5000 {
		return fmt.Errorf("%w: tolerance_bps must be between 0 and 5000", ErrInvalidInput)
	}
	if mode == AddressModeFingerprint && toleranceBps > 0 {
		return ErrToleranceNotAllowed
	}
	return nil
}
