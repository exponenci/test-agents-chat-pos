#!/bin/sh
set -eu

origin="${POS_DEV_GATEWAY_URL:-http://localhost:8081}"
smoke_id="${POS_SMOKE_MESSAGE_ID:-smoke-routine-$(date +%s)-$$}"
smoke_chat="smoke-chat-$smoke_id"

curl -fsS "$origin/healthz" >/dev/null
curl -fsS -X POST "$origin/dev/messages/routine" \
  -H 'Content-Type: application/json' \
  --data "{\"message_id\":\"$smoke_id\",\"user_id\":\"dev-user\",\"chat_id\":\"$smoke_chat\",\"mode\":\"private\",\"text\":\"Покажи утреннюю рутину\"}"

attempt=0
while [ "$attempt" -lt 60 ]; do
  outbox="$(curl -fsS "$origin/dev/outbox")"
  case "$outbox" in
    *\"chat_id\":\"$smoke_chat\",\"text\":\"Не\ удалось\ завершить\ задачу*)
      printf '%s\n' "$outbox" >&2
      echo "dev smoke received a failed run notification" >&2
      exit 1
      ;;
    *\"chat_id\":\"$smoke_chat\",\"text\":\"Утренняя\ рутина*)
      printf '%s\n' "$outbox"
      exit 0
      ;;
  esac
  attempt=$((attempt + 1))
  sleep 1
done

echo "dev smoke timed out waiting for an outbound delivery" >&2
exit 1
