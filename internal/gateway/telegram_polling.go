package gateway

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// TelegramPoller is a local-only ingress adapter. It runs one getUpdates
// stream per bot account and sends each update through the same durable
// Service.Ingest path used by webhooks.
type TelegramPoller struct {
	Service           *Service
	ProviderAccountID string
	Token             string
	Limiter           RateLimiter
	GroupFilter       TelegramGroupFilter
	HTTPClient        *http.Client
	TimeoutSeconds    int
}

func (p TelegramPoller) Run(ctx context.Context) error {
	if p.Service == nil || p.ProviderAccountID == "" || p.Token == "" {
		return errors.New("Telegram poller requires service, provider account and token")
	}
	timeoutSeconds := p.TimeoutSeconds
	if timeoutSeconds == 0 {
		timeoutSeconds = 30
	}
	offset := int64(0)
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		requestCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSeconds+10)*time.Second)
		updates, err := TelegramGetUpdates(requestCtx, p.Token, offset, timeoutSeconds, p.HTTPClient)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		for _, update := range updates {
			if !p.GroupFilter.Accept(update) {
				offset = update.UpdateID + 1
				continue
			}
			message, ok := InboundFromTelegramUpdate(update, p.ProviderAccountID)
			if !ok {
				offset = update.UpdateID + 1
				continue
			}
			if p.Limiter != nil && !p.Limiter.Allow(p.ProviderAccountID+":"+message.Identity.ExternalChatID) {
				// The update is intentionally acknowledged. Retrying a rejected
				// message forever would block every later Telegram update.
				offset = update.UpdateID + 1
				continue
			}
			if _, err := p.Service.Ingest(ctx, message); err != nil {
				return err
			}
			offset = update.UpdateID + 1
		}
	}
}
