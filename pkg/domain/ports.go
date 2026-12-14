package domain

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

type MatchStatus string

const (
	MatchStatusMatched     MatchStatus = "matched"
	MatchStatusUnmatched   MatchStatus = "unmatched"
	MatchStatusManualBound MatchStatus = "manual_bound"
)

type WebhookStatus string

const (
	WebhookStatusPending    WebhookStatus = "pending"
	WebhookStatusDelivering WebhookStatus = "delivering"
	WebhookStatusDelivered  WebhookStatus = "delivered"
	WebhookStatusFailed     WebhookStatus = "failed"
)

type Project struct {
	ID                 string
	TenantID           string
	Name               string
	APIKey             string
	APISecretEnc       string
	WebhookURL         string
	WebhookSecretEnc   string
	WebhookEvents      []string // empty means subscribed to all events (CE default)
	EasyPayEnabled     bool
	EasyPaySecretEnc   string
	UnderpaidTolBps    int
	OrderTTLSeconds    int
	GracePeriodSeconds int
	CreatedAt          time.Time
}

// AllowsWebhookEvent returns true if the project is subscribed to eventType.
// An empty WebhookEvents slice subscribes to all events for backward compatibility.
func (p *Project) AllowsWebhookEvent(eventType string) bool {
	if p == nil || len(p.WebhookEvents) == 0 {
		return true
	}
	for _, ev := range p.WebhookEvents {
		if ev == "*" || ev == eventType {
			return true
		}
	}
	return false
}

type WalletAddress struct {
	ID                  string
	TenantID            string
	ProjectID           string
	Chain               string
	Asset               string
	Address             string
	Mode                AddressMode
	NextDerivationIndex int64
	IsEnabled           bool
	CreatedAt           time.Time
}

type TransferEvent struct {
	Chain       string
	Asset       string
	TxHash      string
	LogIndex    uint32
	BlockNumber uint64
	BlockHash   string
	FromAddress string
	ToAddress   string
	AmountRaw   string
	Decimals    uint8
	Timestamp   int64
}

type ChainTransaction struct {
	ID            string
	TenantID      string
	ProjectID     string
	OrderID       *string // nil for orphan/unmatched transfers
	MatchStatus   MatchStatus
	Chain         string
	Asset         string
	TxHash        string
	LogIndex      uint32
	BlockNumber   uint64
	BlockHash     string
	FromAddress   string
	ToAddress     string
	Amount        decimal.Decimal
	Confirmations int
	IsReorged     bool
	DetectedAt    time.Time
}

type WebhookDelivery struct {
	ID             string
	TenantID       string
	OrderID        string
	EventType      string
	TargetURL      string
	Payload        string
	Status         WebhookStatus
	AttemptCount   int
	LockedUntil    *time.Time
	NextRetryAt    time.Time
	LastHTTPStatus *int
	LastError      string
	CreatedAt      time.Time
}

type AdminUser struct {
	ID                 string
	Username           string
	PasswordHash       string
	TOTPSecretEnc      string
	TOTPEnabled        bool
	MustChangePassword bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type OrderFilter struct {
	ProjectID string
	Status    string
	Query     string
	Limit     int
	Offset    int
}

type SettlementSource string

const (
	SettlementSourceOnchain        SettlementSource = "onchain"
	SettlementSourceManualMarkPaid SettlementSource = "manual_mark_paid"
	SettlementSourceManualBind     SettlementSource = "manual_bind"
)

type AlertEvent struct {
	TenantID  string
	ProjectID string
	OrderID   string
	EventType string
	Title     string
	Body      string
}

type tenantIDContextKey struct{}

// WithTenantID attaches a tenant ID to ctx for downstream providers (e.g. RateProvider).
func WithTenantID(ctx context.Context, tenantID string) context.Context {
	return context.WithValue(ctx, tenantIDContextKey{}, tenantID)
}

// TenantIDFromContext returns the tenant ID attached to ctx by WithTenantID, or "".
func TenantIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(tenantIDContextKey{}).(string); ok {
		return v
	}
	return ""
}

type AdminSession struct {
	ID        string
	UserID    string
	CSRFToken string
	ExpiresAt time.Time
	CreatedAt time.Time
}

type ChainConfig struct {
	ChainID               string
	Name                  string
	Family                string // "evm" | "tron" | "solana"
	TokenStandard         string
	EVMChainID            uint64
	ExplorerTxBaseURL     string
	ExplorerTokenBaseURL  string
	RPCURLs               []string
	APIKeyEnc             string
	RequiredConfirmations int
	ReorgLookbackBlocks   uint64
	MaxScanBlockRange     uint64
	IsEnabled             bool
	SortOrder             int
	UpdatedAt             time.Time
}

type TokenConfig struct {
	ID              string
	ChainID         string
	Symbol          string
	Aliases         []string
	ContractAddress string
	Decimals        uint8
	IsEnabled       bool
	SortOrder       int
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Store is the root persistence boundary supporting Transactional Outbox via RunInTx.
type Store interface {
	Ping(ctx context.Context) error
	Close() error
	RunInTx(ctx context.Context, fn func(ctx context.Context, tx TxStore) error) error
	TxStore
}

// TxStore exposes repository operations executable either standalone or inside a transaction.
type TxStore interface {
	// Projects & Wallets
	CreateProject(ctx context.Context, p *Project) error
	UpdateProject(ctx context.Context, p *Project) error
	GetProjectByID(ctx context.Context, tenantID, id string) (*Project, error)
	GetProjectByAPIKey(ctx context.Context, apiKey string) (*Project, error)
	ListProjects(ctx context.Context, tenantID string) ([]*Project, error)

	CreateWalletAddress(ctx context.Context, w *WalletAddress) error
	SetWalletEnabled(ctx context.Context, tenantID, walletID string, enabled bool) error
	DeleteWalletAddress(ctx context.Context, tenantID, walletID string) error
	ListWallets(ctx context.Context, tenantID string) ([]*WalletAddress, error)
	ListEnabledWallets(ctx context.Context, projectID, chain, asset string) ([]*WalletAddress, error)
	FindWalletByAddress(ctx context.Context, chain, asset, address string) (*WalletAddress, error)

	// Orders
	CreateOrder(ctx context.Context, order *Order) error
	GetOrderByID(ctx context.Context, tenantID, id string) (*Order, error)
	GetOrderByMerchantOrderID(ctx context.Context, projectID, merchantOrderID string) (*Order, error)
	GetOrderByCheckoutToken(ctx context.Context, token string) (*Order, error)
	GetOrderByIdempotencyKey(ctx context.Context, projectID, key string) (*Order, error)
	ListOrders(ctx context.Context, tenantID string, limit int) ([]*Order, error)
	ListOrdersFiltered(ctx context.Context, tenantID string, filter OrderFilter) ([]*Order, int, error)
	ListActiveExpectedAmounts(ctx context.Context, chain, asset, receiveAddress string) ([]decimal.Decimal, error)
	FindMatchingOrderForTransfer(ctx context.Context, chain, asset, receiveAddress string, amount decimal.Decimal, now time.Time) (*Order, error)
	ExpireOverdueOrders(ctx context.Context, now time.Time) ([]*Order, error)
	UpdateOrderWithVersion(ctx context.Context, order *Order) error
	ListWatchAddresses(ctx context.Context, chain string, now time.Time) ([]string, error)

	// On-chain Transactions
	HasChainTransaction(ctx context.Context, chain, txHash string, logIndex uint32) (bool, error)
	UpsertChainTransaction(ctx context.Context, tx *ChainTransaction) error
	ListTransactionsByOrder(ctx context.Context, orderID string) ([]*ChainTransaction, error)
	ListUnconfirmedTransactions(ctx context.Context, chain string) ([]*ChainTransaction, error)
	ListUnmatchedTransactions(ctx context.Context, tenantID string, limit int) ([]*ChainTransaction, error)
	GetChainTransactionByID(ctx context.Context, id string) (*ChainTransaction, error)

	// Scanner Cursors
	GetScannerCursor(ctx context.Context, chain string) (uint64, bool, error)
	UpsertScannerCursor(ctx context.Context, chain string, block uint64) error

	// Webhook Outbox
	EnqueueWebhook(ctx context.Context, delivery *WebhookDelivery) error
	ClaimDueWebhooks(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]*WebhookDelivery, error)
	UpdateWebhookDelivery(ctx context.Context, delivery *WebhookDelivery) error
	GetWebhookDeliveryByID(ctx context.Context, id string) (*WebhookDelivery, error)
	ListWebhookDeliveries(ctx context.Context, tenantID string, limit int) ([]*WebhookDelivery, error)

	// Admin Users & Sessions
	CreateAdminUser(ctx context.Context, u *AdminUser) error
	GetAdminUserByID(ctx context.Context, id string) (*AdminUser, error)
	GetAdminUserByUsername(ctx context.Context, username string) (*AdminUser, error)
	UpdateAdminUser(ctx context.Context, u *AdminUser) error
	CountAdminUsers(ctx context.Context) (int, error)
	CreateAdminSession(ctx context.Context, sess *AdminSession) error
	GetAdminSession(ctx context.Context, sessionID string) (*AdminSession, error)
	DeleteAdminSession(ctx context.Context, sessionID string) error
	DeleteAdminSessionsByUser(ctx context.Context, userID string) error
	DeleteExpiredAdminSessions(ctx context.Context, now time.Time) (int64, error)

	// Dynamic Chain & Token Configs
	ListChainConfigs(ctx context.Context) ([]*ChainConfig, error)
	GetChainConfig(ctx context.Context, chainID string) (*ChainConfig, error)
	UpsertChainConfig(ctx context.Context, cfg *ChainConfig) error
	ListTokenConfigs(ctx context.Context, chainID string) ([]*TokenConfig, error)
	GetTokenConfigByID(ctx context.Context, id string) (*TokenConfig, error)
	CreateTokenConfig(ctx context.Context, tok *TokenConfig) error
	UpdateTokenConfig(ctx context.Context, tok *TokenConfig) error
	DeleteTokenConfig(ctx context.Context, id string) error

	// Global System Settings (KV)
	GetSystemSettings(ctx context.Context) (map[string]string, error)
	SetSystemSettings(ctx context.Context, kv map[string]string) error
}

// ChainScanner abstracts blockchain log/block polling per chain.
type ChainScanner interface {
	ChainID() string
	GetLatestBlock(ctx context.Context) (uint64, error)
	ScanBlockRange(ctx context.Context, fromBlock, toBlock uint64, watchAddresses []string) ([]TransferEvent, error)
	GetTxStatus(ctx context.Context, txHash string) (blockNumber uint64, blockHash string, reverted bool, err error)
}

// TransferHandler decouples scanner from order/settlement logic to prevent circular imports.
type TransferHandler interface {
	HandleTransferEvents(ctx context.Context, chain string, latestBlock uint64, events []TransferEvent) error
	AdvanceConfirmations(ctx context.Context, chain string, latestBlock uint64, scanner ChainScanner) error
}

// RateProvider returns how many USD (stablecoin units) equal 1 unit of fiatCurrency,
// or equivalently converts fiatAmount -> stablecoin USD amount.
type RateProvider interface {
	GetUSDPerFiat(ctx context.Context, fiatCurrency string) (decimal.Decimal, error)
}

// Locker abstracts single-node memory locks vs SaaS distributed Redis locks.
type Locker interface {
	Acquire(ctx context.Context, key string, ttl time.Duration) (release func(), err error)
}

// QuotaGuard abstracts self-hosted Noop vs SaaS tenant plan limits.
type QuotaGuard interface {
	AllowCreateOrder(ctx context.Context, tenantID string) error
}
