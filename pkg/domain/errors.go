package domain

import "errors"

var (
	ErrNotFound             = errors.New("resource not found")
	ErrConflict             = errors.New("resource conflict")
	ErrInvalidTransition    = errors.New("invalid order status transition")
	ErrOptimisticLock       = errors.New("optimistic lock conflict")
	ErrFingerprintExhausted = errors.New("amount fingerprint pool exhausted")
	ErrToleranceNotAllowed  = errors.New("underpaid tolerance is only allowed in xpub mode")
	ErrUnauthorized         = errors.New("unauthorized")
	ErrInvalidInput         = errors.New("invalid input")
	ErrQuotaExceeded        = errors.New("tenant quota exceeded")
	ErrTenantSuspended      = errors.New("tenant account suspended")
)
