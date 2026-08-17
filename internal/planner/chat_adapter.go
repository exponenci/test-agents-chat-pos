package planner

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/sigaziev/agents-chat-pos/internal/model"
)

type ChatModelAdapter struct{ Chat model.Chat }

func (a ChatModelAdapter) Complete(ctx context.Context, request ModelRequest) ([]byte, error) {
	input, err := json.Marshal(request.Input)
	if err != nil {
		return nil, err
	}
	system := request.System + "\nReturn JSON only. The required JSON Schema is:\n" + string(request.ResponseSchema)
	answer, err := a.Chat.Complete(ctx, []model.Message{{Role: "system", Content: system}, {Role: "user", Content: string(input)}})
	if err != nil {
		return nil, err
	}
	answer = strings.TrimSpace(answer)
	answer = strings.TrimPrefix(answer, "```json")
	answer = strings.TrimPrefix(answer, "```")
	answer = strings.TrimSuffix(answer, "```")
	return []byte(strings.TrimSpace(answer)), nil
}
