package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	platformv1 "github.com/sigaziev/agents-chat-pos/gen/go/pos/platform/v1"
	"github.com/sigaziev/agents-chat-pos/internal/gateway"
)

type GatewayService struct{ Gateway *gateway.Service }

func (s *GatewayService) IngestMessage(ctx context.Context, request *connect.Request[platformv1.IngestMessageRequest]) (*connect.Response[platformv1.IngestMessageResponse], error) {
	if s.Gateway == nil || request.Msg.GetMessage() == nil || request.Msg.GetMessage().GetIdentity() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("message identity is required"))
	}
	message := request.Msg.GetMessage()
	result, err := s.Gateway.Ingest(ctx, gateway.InboundMessage{ExternalMessageID: message.GetExternalMessageId(), Identity: identityFromProto(message.GetIdentity()), Text: message.GetText(), AttachmentRefs: message.GetAttachmentRefs(), ReplyToExternalMessageID: message.GetReplyToExternalMessageId()})
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&platformv1.IngestMessageResponse{DeliveryId: result.DeliveryID, RunId: result.RunID, Duplicate: result.Duplicate, ActorId: result.ActorID, ProviderAccountId: result.ProviderAccountID}), nil
}

func (s *GatewayService) SendMessage(ctx context.Context, request *connect.Request[platformv1.SendMessageRequest]) (*connect.Response[platformv1.SendMessageResponse], error) {
	if s.Gateway == nil || request.Msg.GetIdentity() == nil || request.Msg.GetText() == "" || request.Msg.GetIdempotencyKey() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("identity, text and idempotency key are required"))
	}
	deliveryID, err := s.Gateway.Send(ctx, identityFromProto(request.Msg.GetIdentity()), request.Msg.GetText(), request.Msg.GetArtifactIds(), request.Msg.GetIdempotencyKey())
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(&platformv1.SendMessageResponse{DeliveryId: deliveryID, Status: "sent"}), nil
}

func identityFromProto(identity *platformv1.TransportIdentity) gateway.Identity {
	return gateway.Identity{Provider: identity.GetProvider(), ProviderAccountID: identity.GetProviderAccountId(), ExternalUserID: identity.GetExternalUserId(), ExternalChatID: identity.GetExternalChatId(), ExternalThreadID: identity.GetExternalThreadId(), ConversationMode: identity.GetConversationMode()}
}
