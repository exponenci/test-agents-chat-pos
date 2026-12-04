package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type TelegramBotInfo struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Name     string `json:"first_name"`
}

func TelegramGetMe(ctx context.Context, token string, client *http.Client) (TelegramBotInfo, error) {
	var response struct {
		OK          bool            `json:"ok"`
		Result      TelegramBotInfo `json:"result"`
		Description string          `json:"description"`
	}
	if err := telegramAPI(ctx, token, "getMe", nil, client, &response); err != nil {
		return TelegramBotInfo{}, err
	}
	if !response.OK {
		return TelegramBotInfo{}, errors.New(response.Description)
	}
	return response.Result, nil
}

func TelegramSetWebhook(ctx context.Context, token, webhookURL, secret string, client *http.Client) error {
	if !strings.HasPrefix(webhookURL, "https://") {
		return errors.New("Telegram webhook URL must use https")
	}
	payload := map[string]any{"url": webhookURL, "allowed_updates": []string{"message"}}
	if secret != "" {
		payload["secret_token"] = secret
	}
	var response struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := telegramAPI(ctx, token, "setWebhook", payload, client, &response); err != nil {
		return err
	}
	if !response.OK {
		return errors.New(response.Description)
	}
	return nil
}

// TelegramDeleteWebhook switches a bot from public webhooks to local polling.
// Pending updates are deliberately kept; durable inbox idempotency makes their
// replay safe after a local process restart.
func TelegramDeleteWebhook(ctx context.Context, token string, client *http.Client) error {
	var response struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := telegramAPI(ctx, token, "deleteWebhook", map[string]any{"drop_pending_updates": false}, client, &response); err != nil {
		return err
	}
	if !response.OK {
		return errors.New(response.Description)
	}
	return nil
}

// TelegramGetUpdates retrieves pending updates for the local polling mode.
// Telegram acknowledges all earlier updates once the caller supplies offset.
func TelegramGetUpdates(ctx context.Context, token string, offset int64, timeoutSeconds int, client *http.Client) ([]TelegramUpdate, error) {
	if timeoutSeconds < 1 || timeoutSeconds > 50 {
		return nil, errors.New("Telegram poll timeout must be between 1 and 50 seconds")
	}
	var response struct {
		OK          bool             `json:"ok"`
		Result      []TelegramUpdate `json:"result"`
		Description string           `json:"description"`
	}
	payload := map[string]any{"offset": offset, "timeout": timeoutSeconds, "allowed_updates": []string{"message"}}
	if err := telegramAPI(ctx, token, "getUpdates", payload, client, &response); err != nil {
		return nil, err
	}
	if !response.OK {
		return nil, errors.New(response.Description)
	}
	return response.Result, nil
}

func telegramAPI(ctx context.Context, token, method string, payload any, client *http.Client, target any) error {
	if token == "" {
		return errors.New("Telegram token is not configured")
	}
	if client == nil {
		client = http.DefaultClient
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+token+"/"+method, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		// url.Error can contain the request URL, including the bot token.
		return errors.New("Telegram API request failed")
	}
	defer response.Body.Close()
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		return err
	}
	if response.StatusCode/100 != 2 {
		return fmt.Errorf("Telegram %s failed with HTTP %d", method, response.StatusCode)
	}
	return nil
}
