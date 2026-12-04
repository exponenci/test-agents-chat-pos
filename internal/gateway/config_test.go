package gateway

import "testing"

func TestLoadTelegramBots_SeparatesPublicRoutesFromSecrets(t *testing.T) {
	environment := map[string]string{
		"POS_TELEGRAM_BOT_IDS":                  "routine,finance",
		"POS_TELEGRAM_BOT_ROUTINE_ACTOR_ID":     "routine-coach",
		"POS_TELEGRAM_BOT_ROUTINE_DISPLAY_NAME": "Routine Coach",
		"TELEGRAM_BOT_ROUTINE_TOKEN":            "routine-token",
		"TELEGRAM_BOT_ROUTINE_WEBHOOK_SECRET":   "routine-secret",
		"POS_TELEGRAM_BOT_FINANCE_ACTOR_ID":     "finance-advisor",
		"POS_TELEGRAM_BOT_FINANCE_DISPLAY_NAME": "Finance Advisor",
		"TELEGRAM_BOT_FINANCE_TOKEN":            "finance-token",
		"TELEGRAM_BOT_FINANCE_WEBHOOK_SECRET":   "finance-secret",
	}
	bots, err := LoadTelegramBots(func(name string) string { return environment[name] })
	if err != nil {
		t.Fatal(err)
	}
	if len(bots) != 2 || bots[0].ID != "finance" || bots[0].ActorID != "finance-advisor" || bots[1].ID != "routine" {
		t.Fatalf("bots = %#v", bots)
	}
}

func TestLoadTelegramBots_RequiresCompleteRoute(t *testing.T) {
	environment := map[string]string{"POS_TELEGRAM_BOT_IDS": "finance", "POS_TELEGRAM_BOT_FINANCE_ACTOR_ID": "finance-advisor"}
	if _, err := LoadTelegramBots(func(name string) string { return environment[name] }); err == nil {
		t.Fatal("incomplete bot configuration was accepted")
	}
}

func TestLoadTelegramBotsForIngress_PollingDoesNotRequireWebhookSecret(t *testing.T) {
	environment := map[string]string{
		"POS_TELEGRAM_BOT_IDS":              "finance",
		"POS_TELEGRAM_BOT_FINANCE_ACTOR_ID": "finance-advisor",
		"TELEGRAM_BOT_FINANCE_TOKEN":        "finance-token",
	}
	bots, err := LoadTelegramBotsForIngress(func(name string) string { return environment[name] }, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(bots) != 1 || bots[0].WebhookSecret != "" {
		t.Fatalf("bots = %#v", bots)
	}
}
