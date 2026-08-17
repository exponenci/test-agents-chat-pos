package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/gateway"
)

func main() {
	baseURL := strings.TrimRight(os.Getenv("POS_PUBLIC_GATEWAY_URL"), "/")
	if baseURL == "" {
		log.Fatal("POS_PUBLIC_GATEWAY_URL is required")
	}
	bots, err := gateway.LoadTelegramBots(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 10 * time.Second}
	for _, bot := range bots {
		info, err := gateway.TelegramGetMe(ctx, bot.Token, client)
		if err != nil {
			log.Fatalf("bot %s getMe: %v", bot.ID, err)
		}
		url := baseURL + "/telegram/webhook/" + bot.ID
		if err := gateway.TelegramSetWebhook(ctx, bot.Token, url, bot.WebhookSecret, client); err != nil {
			log.Fatalf("bot %s setWebhook: %v", bot.ID, err)
		}
		log.Printf("telegram_bot=%s username=%s actor=%s webhook=%s", bot.ID, info.Username, bot.ActorID, url)
	}
}
