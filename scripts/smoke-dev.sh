#!/bin/sh
set -eu

origin="${POS_DEV_GATEWAY_URL:-http://localhost:8081}"

curl -fsS "$origin/healthz" >/dev/null
curl -fsS -X POST "$origin/dev/messages/routine" \
  -H 'Content-Type: application/json' \
  --data '{"message_id":"smoke-routine-1","user_id":"dev-user","chat_id":"smoke-chat","mode":"private","text":"Покажи утреннюю рутину"}'

attempt=0
while [ "$attempt" -lt 60 ]; do
  outbox="$(curl -fsS "$origin/dev/outbox")"
  case "$outbox" in
    *smoke-chat*) printf '%s\n' "$outbox"; exit 0 ;;
  esac
  attempt=$((attempt + 1))
  sleep 1
done

echo "dev smoke timed out waiting for an outbound delivery" >&2
exit 1
