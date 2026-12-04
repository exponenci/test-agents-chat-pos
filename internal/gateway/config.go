package gateway

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var telegramBotIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// TelegramBotConfig contains one public bot persona and its secret-bearing
// transport configuration. DisplayName is informational; the visible Telegram
// name and username are controlled through BotFather.
type TelegramBotConfig struct {
	ID            string
	ActorID       string
	DisplayName   string
	Token         string
	WebhookSecret string
}

// LoadTelegramBots reads a list of bot IDs from POS_TELEGRAM_BOT_IDS. Public
// metadata uses POS_TELEGRAM_BOT_<ID>_* variables, while secrets use the
// TELEGRAM_BOT_<ID>_* namespace. Hyphens in an ID become underscores in names.
// The former singular variables remain supported as a development fallback.
func LoadTelegramBots(lookup func(string) string) ([]TelegramBotConfig, error) {
	return LoadTelegramBotsForIngress(lookup, true)
}

// LoadTelegramBotsForIngress loads bot routes for either public webhooks or
// local polling. Polling authenticates directly with Telegram and therefore
// has no use for webhook secrets.
func LoadTelegramBotsForIngress(lookup func(string) string, requireWebhookSecret bool) ([]TelegramBotConfig, error) {
	if lookup == nil {
		return nil, errors.New("environment lookup is required")
	}
	rawIDs := strings.TrimSpace(lookup("POS_TELEGRAM_BOT_IDS"))
	if rawIDs == "" {
		if lookup("TELEGRAM_BOT_TOKEN") == "" {
			return nil, nil
		}
		return []TelegramBotConfig{{
			ID:            "default",
			ActorID:       valueOr(lookup("POS_DEFAULT_ACTOR_ID"), "generalist"),
			DisplayName:   "Default assistant",
			Token:         lookup("TELEGRAM_BOT_TOKEN"),
			WebhookSecret: lookup("TELEGRAM_WEBHOOK_SECRET"),
		}}, nil
	}
	seen := make(map[string]bool)
	var bots []TelegramBotConfig
	for _, rawID := range strings.Split(rawIDs, ",") {
		botID := strings.TrimSpace(rawID)
		if !telegramBotIDPattern.MatchString(botID) {
			return nil, fmt.Errorf("invalid Telegram bot ID %q", botID)
		}
		if seen[botID] {
			return nil, fmt.Errorf("duplicate Telegram bot ID %q", botID)
		}
		seen[botID] = true
		key := strings.ToUpper(strings.ReplaceAll(botID, "-", "_"))
		publicPrefix := "POS_TELEGRAM_BOT_" + key
		secretPrefix := "TELEGRAM_BOT_" + key
		bot := TelegramBotConfig{
			ID:            botID,
			ActorID:       strings.TrimSpace(lookup(publicPrefix + "_ACTOR_ID")),
			DisplayName:   valueOr(strings.TrimSpace(lookup(publicPrefix+"_DISPLAY_NAME")), botID),
			Token:         lookup(secretPrefix + "_TOKEN"),
			WebhookSecret: lookup(secretPrefix + "_WEBHOOK_SECRET"),
		}
		if bot.ActorID == "" || bot.Token == "" || (requireWebhookSecret && bot.WebhookSecret == "") {
			requirements := "actor ID and token"
			if requireWebhookSecret {
				requirements += ", and webhook secret"
			}
			return nil, fmt.Errorf("Telegram bot %q requires %s", botID, requirements)
		}
		bots = append(bots, bot)
	}
	sort.Slice(bots, func(i, j int) bool { return bots[i].ID < bots[j].ID })
	return bots, nil
}

// LoadActorAccounts returns the non-secret actor-to-bot mapping used by core
// when specialists speak in a shared group.
func LoadActorAccounts(lookup func(string) string) (map[string]string, error) {
	result := make(map[string]string)
	rawIDs := strings.TrimSpace(lookup("POS_TELEGRAM_BOT_IDS"))
	if rawIDs == "" {
		return result, nil
	}
	for _, rawID := range strings.Split(rawIDs, ",") {
		botID := strings.TrimSpace(rawID)
		if !telegramBotIDPattern.MatchString(botID) {
			return nil, fmt.Errorf("invalid Telegram bot ID %q", botID)
		}
		key := strings.ToUpper(strings.ReplaceAll(botID, "-", "_"))
		actorID := strings.TrimSpace(lookup("POS_TELEGRAM_BOT_" + key + "_ACTOR_ID"))
		if actorID == "" {
			return nil, fmt.Errorf("Telegram bot %q requires actor ID", botID)
		}
		if existing := result[actorID]; existing != "" && existing != botID {
			return nil, fmt.Errorf("actor %q is mapped to multiple Telegram bots", actorID)
		}
		result[actorID] = botID
	}
	return result, nil
}

func valueOr(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}
