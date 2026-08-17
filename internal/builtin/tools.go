// Package builtin implements local capabilities that belong to POS itself.
// External providers remain behind MCP bindings.
package builtin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sigaziev/agents-chat-pos/internal/capability"
	"github.com/sigaziev/agents-chat-pos/internal/mcp"
)

type Definition struct {
	ID   string
	Risk uint8
}

var Definitions = []Definition{
	{ID: "assistant.respond", Risk: 1}, {ID: "workspace.context.read", Risk: 0}, {ID: "journal.entry.write", Risk: 1}, {ID: "task.create", Risk: 1},
	{ID: "routine.checklist.generate", Risk: 1}, {ID: "routine.log", Risk: 1}, {ID: "routine.reconcile", Risk: 1}, {ID: "message.send", Risk: 2}, {ID: "schedule.create", Risk: 2}, {ID: "schedule.create_once", Risk: 2},
	{ID: "research.search", Risk: 0}, {ID: "document.write", Risk: 1}, {ID: "code.write", Risk: 2}, {ID: "code.test", Risk: 2}, {ID: "production.deploy", Risk: 4},
}

func RegisterCapabilities(registry *capability.Registry) error {
	for _, definition := range Definitions {
		if err := registry.Put(capability.Capability{ID: definition.ID, Version: "1.0.0", Name: definition.ID, Status: capability.StatusAvailable, RiskLevel: definition.Risk, Source: "builtin"}); err != nil {
			return err
		}
	}
	return nil
}

type Tools struct{ Pool *pgxpool.Pool }

func (t Tools) Register(client *mcp.LocalClient) {
	client.Register("assistant.respond", mcp.ToolFunc(t.respond))
	client.Register("workspace.context.read", mcp.ToolFunc(t.contextRead))
	client.Register("journal.entry.write", mcp.ToolFunc(func(ctx context.Context, call mcp.Call) (mcp.Result, error) {
		return t.writeItem(ctx, call, "journal.entry", "Запись в дневнике")
	}))
	client.Register("task.create", mcp.ToolFunc(func(ctx context.Context, call mcp.Call) (mcp.Result, error) {
		return t.writeItem(ctx, call, "task", "Задача")
	}))
	client.Register("routine.log", mcp.ToolFunc(func(ctx context.Context, call mcp.Call) (mcp.Result, error) {
		return t.writeItem(ctx, call, "routine.log", "Отметка рутины")
	}))
	client.Register("routine.reconcile", mcp.ToolFunc(t.reconcileRoutine))
	client.Register("routine.checklist.generate", mcp.ToolFunc(t.checklist))
	client.Register("message.send", mcp.ToolFunc(t.message))
	for _, id := range []string{"research.search", "document.write", "code.write", "code.test", "production.deploy"} {
		capabilityID := id
		client.Register(capabilityID, mcp.ToolFunc(func(_ context.Context, call mcp.Call) (mcp.Result, error) {
			return encoded(map[string]any{"capability": capabilityID, "status": "requires_configured_adapter", "executed": false, "idempotency_key": call.IdempotencyKey}), nil
		}))
	}
}

func (t Tools) reconcileRoutine(ctx context.Context, call mcp.Call) (mcp.Result, error) {
	workspaceID := argument(call.Arguments, "workspace_id")
	if workspaceID == "" {
		return mcp.Result{}, errors.New("workspace_id is required")
	}
	latest := ""
	if t.Pool != nil {
		var body []byte
		if err := t.Pool.QueryRow(ctx, `SELECT body_proto FROM items WHERE workspace_id=$1 AND kind='routine.log' AND status<>4 ORDER BY created_at DESC LIMIT 1`, workspaceID).Scan(&body); err == nil {
			latest = goal(body)
		}
	}
	lower := strings.ToLower(latest)
	var questions []string
	if !strings.Contains(lower, "выпил") && !strings.Contains(lower, "лекар") {
		questions = append(questions, "Удалось выпить воду и лекарства?")
	}
	if !strings.Contains(lower, "позавтрак") && !strings.Contains(lower, "завтрак") {
		questions = append(questions, "Удалось позавтракать?")
	}
	if !strings.Contains(lower, "гигиен") && !strings.Contains(lower, "умыл") && !strings.Contains(lower, "душ") {
		questions = append(questions, "Удалось выполнить утреннюю гигиену?")
	}
	if strings.Contains(lower, "зарядк") && (strings.Contains(lower, "не сделал") || strings.Contains(lower, "не выполнил")) {
		questions = append(questions, "Почему сегодня не получилось сделать зарядку?")
	} else if !strings.Contains(lower, "зарядк") && !strings.Contains(lower, "размин") {
		questions = append(questions, "Удалось сделать короткую разминку?")
	}
	message := "Вечерняя сверка: всё отмечено, дополнительных вопросов нет."
	if len(questions) > 0 {
		message = "Вечерняя сверка — уточню только неизвестное:\n- " + strings.Join(questions, "\n- ")
	}
	return encoded(map[string]any{"message": message, "questions": questions, "source_log": latest}), nil
}

func (Tools) respond(_ context.Context, call mcp.Call) (mcp.Result, error) {
	return encoded(map[string]any{"message": "Запрос принят и обработан локальным агентом.", "input": json.RawMessage(call.Arguments), "mode": "token-free"}), nil
}

func (t Tools) contextRead(ctx context.Context, call mcp.Call) (mcp.Result, error) {
	if t.Pool == nil {
		return encoded(map[string]any{"items": []any{}, "mode": "memory"}), nil
	}
	workspaceID := argument(call.Arguments, "workspace_id")
	if workspaceID == "" {
		return mcp.Result{}, errors.New("workspace_id is required")
	}
	rows, err := t.Pool.Query(ctx, `SELECT kind,title,convert_from(body_proto,'UTF8'),effective_at,created_at FROM items WHERE workspace_id=$1 AND status<>4 ORDER BY COALESCE(effective_at,created_at) DESC LIMIT 20`, workspaceID)
	if err != nil {
		return mcp.Result{}, err
	}
	defer rows.Close()
	var items []map[string]any
	for rows.Next() {
		var kind, title, body string
		var effective *time.Time
		var created time.Time
		if err := rows.Scan(&kind, &title, &body, &effective, &created); err != nil {
			return mcp.Result{}, err
		}
		items = append(items, map[string]any{"kind": kind, "title": title, "body": body, "effective_at": effective, "created_at": created})
	}
	return encoded(map[string]any{"items": items, "mode": "durable"}), rows.Err()
}

func (t Tools) writeItem(ctx context.Context, call mcp.Call, kind, defaultTitle string) (mcp.Result, error) {
	workspaceID := argument(call.Arguments, "workspace_id")
	text := goal(call.Arguments)
	if workspaceID == "" {
		return mcp.Result{}, errors.New("workspace_id is required")
	}
	if strings.TrimSpace(text) == "" {
		return mcp.Result{}, errors.New("item text is required")
	}
	id := deterministicID(kind + ":" + workspaceID + ":" + call.IdempotencyKey)
	body, _ := json.Marshal(map[string]string{"text": text})
	if t.Pool != nil {
		_, err := t.Pool.Exec(ctx, `INSERT INTO items(id,workspace_id,kind,title,status,body_type,body_proto,effective_at) VALUES($1,$2,$3,$4,1,'pos.item.v1.JsonBody',$5,now()) ON CONFLICT(id) DO NOTHING`, id, workspaceID, kind, defaultTitle, body)
		if err != nil {
			return mcp.Result{}, err
		}
	}
	return encoded(map[string]any{"item_id": id, "kind": kind, "text": text, "persisted": t.Pool != nil, "message": defaultTitle + " сохранена."}), nil
}

func (Tools) checklist(_ context.Context, call mcp.Call) (mcp.Result, error) {
	return encoded(map[string]any{"message": "Утренняя рутина:\n☐ вода и лекарства\n☐ завтрак\n☐ гигиена\n☐ короткая разминка\n\nНапишите, что выполнено и что пропущено — вечером я уточню только неизвестное.", "entries": []map[string]any{{"id": "medication", "title": "вода и лекарства"}, {"id": "breakfast", "title": "завтрак"}, {"id": "hygiene", "title": "гигиена"}, {"id": "exercise", "title": "короткая разминка", "require_skip_reason": true}}, "idempotency_key": call.IdempotencyKey}), nil
}

func (Tools) message(_ context.Context, call mcp.Call) (mcp.Result, error) {
	message := argument(call.Arguments, "message")
	if message == "" {
		message = "Готово. Результат сохранён в workspace."
	}
	return encoded(map[string]any{"message": message, "idempotency_key": call.IdempotencyKey}), nil
}

func encoded(value any) mcp.Result {
	content, _ := json.Marshal(value)
	return mcp.Result{Content: content}
}
func argument(input []byte, key string) string {
	var values map[string]any
	if json.Unmarshal(input, &values) == nil {
		if value, ok := values[key].(string); ok {
			return value
		}
	}
	return ""
}
func goal(input []byte) string {
	for _, key := range []string{"text", "goal", "objective", "task"} {
		if value := argument(input, key); value != "" {
			return value
		}
	}
	return strings.TrimSpace(string(input))
}
func deterministicID(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:16])
}
