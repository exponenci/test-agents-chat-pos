package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"os"
	"strings"

	"github.com/sigaziev/agents-chat-pos/internal/persona"
	"github.com/sigaziev/agents-chat-pos/internal/postgres"
)

func main() {
	ctx := context.Background()
	pool, err := postgres.Open(ctx, os.Getenv("POS_DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	workspaceID := valueOr(os.Getenv("POS_DEFAULT_WORKSPACE_ID"), "00000000000000000000000000000001")
	workspaceName := valueOr(os.Getenv("POS_DEFAULT_WORKSPACE_NAME"), "Personal workspace")
	timezone := valueOr(os.Getenv("POS_DEFAULT_TIMEZONE"), "Europe/Moscow")
	if _, err := pool.Exec(ctx, "INSERT INTO workspaces(id,name,timezone) VALUES($1,$2,$3) ON CONFLICT(id) DO UPDATE SET name=EXCLUDED.name,timezone=EXCLUDED.timezone,updated_at=now()", workspaceID, workspaceName, timezone); err != nil {
		log.Fatal(err)
	}
	store := persona.NewPostgresStore(pool)
	team := persona.DefaultTeam()
	for _, actorID := range configuredActors(os.Getenv("POS_ACTOR_IDS")) {
		spec, ok := team[actorID]
		if !ok {
			spec = persona.Spec{ID: specID(actorID), Version: 1, Name: actorID, Role: "specialist", Instructions: "Complete assigned work within policy boundaries.", SerializeByActor: true}
		}
		if err := store.PutSpec(spec); err != nil {
			log.Fatal(err)
		}
		if err := store.BindActor(workspaceID, actorID, spec.ID, spec.Version); err != nil {
			log.Fatal(err)
		}
		log.Printf("workspace=%s actor=%s persona=%s version=%d", workspaceID, actorID, spec.Name, spec.Version)
	}
}

func configuredActors(value string) []string {
	if strings.TrimSpace(value) == "" {
		value = "generalist"
	}
	seen := make(map[string]bool)
	var result []string
	for _, item := range strings.Split(value, ",") {
		actorID := strings.TrimSpace(item)
		if actorID != "" && !seen[actorID] {
			seen[actorID] = true
			result = append(result, actorID)
		}
	}
	return result
}

func valueOr(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func specID(actorID string) string {
	digest := sha256.Sum256([]byte("pos/persona/" + actorID))
	return hex.EncodeToString(digest[:16])
}
