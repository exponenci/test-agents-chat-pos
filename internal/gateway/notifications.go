package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

type MessageSender interface {
	Send(context.Context, Identity, string, []string, string) (string, error)
}

// NotificationDispatcher preserves the originating conversation. In shared
// groups a specialist may speak through its own bot account; private replies
// stay with the bot the user explicitly contacted.
type NotificationDispatcher struct {
	Sender        MessageSender
	ActorAccounts map[string]string
}

func (d NotificationDispatcher) Handle(ctx context.Context, notification workflow.Notification) error {
	if d.Sender == nil || notification.Run == nil {
		return nil
	}
	conversation := notification.Run.Conversation
	if conversation.Provider == "" || conversation.ProviderAccountID == "" || conversation.ExternalChatID == "" {
		return nil
	}
	if conversation.Mode == "private" && notification.Kind == workflow.NotificationStepSucceeded {
		return nil
	}
	accountID := conversation.ProviderAccountID
	if conversation.Mode == "group" && notification.ActorID != "" {
		if specialist := d.ActorAccounts[notification.ActorID]; specialist != "" {
			accountID = specialist
		}
	}
	text := notificationText(notification)
	if text == "" {
		return nil
	}
	identity := Identity{Provider: conversation.Provider, ProviderAccountID: accountID, ExternalUserID: conversation.ExternalUserID, ExternalChatID: conversation.ExternalChatID, ExternalThreadID: conversation.ExternalThreadID, ConversationMode: conversation.Mode}
	key := fmt.Sprintf("run:%s:%s:%s:%d", notification.Run.ID, notification.Kind, notification.StepID, notification.Attempt)
	_, err := d.Sender.Send(ctx, identity, text, nil, key)
	return err
}

func (d NotificationDispatcher) Approval(ctx context.Context, run *workflow.Run, stepID, actorID, token, argsHash string) error {
	if run == nil {
		return nil
	}
	return d.Handle(ctx, workflow.Notification{Kind: workflow.NotificationApprovalNeeded, Run: run, StepID: stepID, ActorID: actorID, ApprovalToken: token, ArgsHash: argsHash})
}

func notificationText(notification workflow.Notification) string {
	actor := notification.ActorID
	if actor == "" && notification.Run != nil {
		actor = notification.Run.CreatedBy
	}
	prefix := ""
	if notification.Run != nil && notification.Run.Conversation.Mode == "group" && actor != "" {
		prefix = "[" + actor + "] "
	}
	switch notification.Kind {
	case workflow.NotificationApprovalNeeded:
		return fmt.Sprintf("%sНужно подтверждение действия. Ответьте:\n/approve %s %s %s", prefix, notification.Run.ID, notification.StepID, notification.ApprovalToken)
	case workflow.NotificationRetrying:
		return fmt.Sprintf("%sПовторяю шаг после ошибки %s: %s", prefix, notification.ErrorCode, notification.ErrorMessage)
	case workflow.NotificationRunFailed:
		return fmt.Sprintf("%sНе удалось завершить задачу (%s): %s", prefix, notification.ErrorCode, notification.ErrorMessage)
	case workflow.NotificationRunBlocked:
		return fmt.Sprintf("%sЗадача приостановлена (%s): %s", prefix, notification.ErrorCode, notification.ErrorMessage)
	case workflow.NotificationRunCanceled:
		return prefix + "Задача отменена."
	case workflow.NotificationStepSucceeded, workflow.NotificationRunSucceeded:
		output := humanOutput(notification.Output)
		if output == "" {
			if notification.Kind == workflow.NotificationRunSucceeded {
				output = "Задача завершена."
			} else {
				return ""
			}
		}
		return prefix + output
	default:
		return ""
	}
}

func humanOutput(output []byte) string {
	trimmed := strings.TrimSpace(string(output))
	if trimmed == "" {
		return ""
	}
	var value map[string]any
	if json.Unmarshal(output, &value) == nil {
		for _, key := range []string{"message", "opinion", "text", "summary"} {
			if text, ok := value[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return trimmed
}
