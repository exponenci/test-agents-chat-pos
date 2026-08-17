package gateway

import (
	"context"

	"connectrpc.com/connect"
	platformv1 "github.com/sigaziev/agents-chat-pos/gen/go/pos/platform/v1"
	platformconnect "github.com/sigaziev/agents-chat-pos/gen/go/pos/platform/v1/platformv1connect"
)

type RemoteSender struct {
	Client platformconnect.GatewayCommandServiceClient
}

func (s RemoteSender) Send(ctx context.Context, identity Identity, text string, artifactIDs []string, idempotencyKey string) (string, error) {
	response, err := s.Client.SendMessage(ctx, connect.NewRequest(&platformv1.SendMessageRequest{Identity: &platformv1.TransportIdentity{Provider: identity.Provider, ProviderAccountId: identity.ProviderAccountID, ExternalUserId: identity.ExternalUserID, ExternalChatId: identity.ExternalChatID, ExternalThreadId: identity.ExternalThreadID, ConversationMode: identity.ConversationMode}, Text: text, ArtifactIds: artifactIDs, IdempotencyKey: idempotencyKey}))
	if err != nil {
		return "", err
	}
	return response.Msg.GetDeliveryId(), nil
}
