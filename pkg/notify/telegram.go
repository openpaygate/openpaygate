package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

var telegramBotTokenRE = regexp.MustCompile(`^\d+:[A-Za-z0-9_-]{20,}$`)

type tgMessage struct {
	title string
	body  string
}

// TelegramNotifier sends non-blocking operational alerts via a bounded queue (no unbounded goroutines)
// and strips BOT_TOKEN from all error logs.
type TelegramNotifier struct {
	mu           sync.RWMutex
	enabled      bool
	botToken     string
	chatID       string
	client       *http.Client
	queue        chan tgMessage
	once         sync.Once
	workerCtx    context.Context
	workerCancel context.CancelFunc
	done         chan struct{}
	closed       bool
}

func NewTelegramNotifier(botToken, chatID string) *TelegramNotifier {
	botToken = strings.TrimSpace(botToken)
	chatID = strings.TrimSpace(chatID)
	if botToken == "" || chatID == "" {
		return nil
	}
	return NewDynamicTelegramNotifier(true, botToken, chatID)
}

func NewDynamicTelegramNotifier(enabled bool, botToken, chatID string) *TelegramNotifier {
	wCtx, wCancel := context.WithCancel(context.Background())
	t := &TelegramNotifier{
		enabled:  enabled,
		botToken: strings.TrimSpace(botToken),
		chatID:   strings.TrimSpace(chatID),
		client: &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		queue:        make(chan tgMessage, 64),
		workerCtx:    wCtx,
		workerCancel: wCancel,
		done:         make(chan struct{}),
	}
	t.startWorker()
	return t
}

func (t *TelegramNotifier) startWorker() {
	t.once.Do(func() {
		go func() {
			defer close(t.done)
			for {
				select {
				case <-t.workerCtx.Done():
					return
				case msg := <-t.queue:
					ctx, cancel := context.WithTimeout(t.workerCtx, 6*time.Second)
					if err := t.Send(ctx, msg.title, msg.body); err != nil && t.workerCtx.Err() == nil {
						slog.Warn("telegram alert failed", "title", msg.title, "err", err)
					}
					cancel()
				}
			}
		}()
	})
}

// Close cancels the background worker and waits briefly for any in-flight alert to terminate cleanly.
func (t *TelegramNotifier) Close() {
	if t == nil {
		return
	}
	t.mu.Lock()
	alreadyClosed := t.closed
	if !t.closed {
		t.closed = true
		if t.workerCancel != nil {
			t.workerCancel()
		}
	}
	t.mu.Unlock()
	if !alreadyClosed && t.done != nil {
		select {
		case <-t.done:
		case <-time.After(2 * time.Second):
		}
	}
}

func (t *TelegramNotifier) Update(enabled bool, botToken, chatID string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.enabled = enabled
	t.botToken = strings.TrimSpace(botToken)
	t.chatID = strings.TrimSpace(chatID)
	t.mu.Unlock()
}

func (t *TelegramNotifier) credentials() (string, string, bool) {
	if t == nil {
		return "", "", false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.enabled || t.botToken == "" || t.chatID == "" {
		return "", "", false
	}
	return t.botToken, t.chatID, true
}

func (t *TelegramNotifier) SendAsync(title, body string) {
	if _, _, ok := t.credentials(); !ok {
		return
	}
	select {
	case t.queue <- tgMessage{title: title, body: body}:
	default:
		slog.Warn("telegram alert queue full, dropping alert", "title", title)
	}
}

func (t *TelegramNotifier) Send(ctx context.Context, title, body string) error {
	botToken, chatID, ok := t.credentials()
	if !ok {
		return nil
	}
	if !telegramBotTokenRE.MatchString(botToken) {
		return fmt.Errorf("invalid telegram bot token format")
	}
	// Plain text avoids Markdown 400 errors on underscores in order IDs / hashes.
	payload, err := json.Marshal(map[string]any{
		"chat_id": chatID,
		"text":    fmt.Sprintf("[%s]\n%s", title, body),
	})
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", botToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build telegram request failed")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		// Sanitize *url.Error so BOT_TOKEN is never leaked into logs!
		var ue *url.Error
		if errors.As(err, &ue) {
			return fmt.Errorf("telegram request failed: %v", ue.Err)
		}
		return fmt.Errorf("telegram request failed")
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telegram api status %d", resp.StatusCode)
	}
	return nil
}
