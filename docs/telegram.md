# Telegram personas

POS deliberately supports multiple user-visible Telegram bots. Each bot is a distinct provider account with its own BotFather name, username, token, webhook secret, outbound transport, and trusted mapping to one internal actor. The bots share the same Gateway and workspace infrastructure, but Telegram presents them as separate conversation partners.

## Recommended initial team

Five bots are a useful starting point, not a hard platform limit:

| Bot ID | Suggested display name | Suggested username pattern | Actor ID | Role |
|---|---|---|---|---|
| `chief` | Chief Assistant | `<workspace>_chief_bot` | `generalist` | primary contact, triage, delegation, synthesis |
| `finance` | Finance Advisor | `<workspace>_finance_bot` | `finance-advisor` | budgets, planning, financial records and research |
| `routine` | Routine Coach | `<workspace>_routine_bot` | `routine-coach` | morning/evening routines, checklists, follow-ups |
| `therapist` | Wellbeing Companion | `<workspace>_wellbeing_bot` | `therapist` | reflection and emotional support, with explicit non-clinical boundaries |
| `developer` | Builder | `<workspace>_builder_bot` | `developer` | technical work and self-evolution tasks |

Telegram usernames are globally unique, so replace `<workspace>` with a personal or product prefix. Display names are controlled in BotFather; `POS_TELEGRAM_BOT_*_DISPLAY_NAME` is local descriptive metadata and does not rename a Telegram account.

Start with fewer bots by listing only the desired IDs. Additional personas require another ID and three public/secret settings; no Gateway code change is needed.

## Configuration

```env
POS_ACTOR_IDS=generalist,finance-advisor,routine-coach,therapist,developer
POS_TELEGRAM_BOT_IDS=chief,finance,routine,therapist,developer

POS_TELEGRAM_BOT_FINANCE_ACTOR_ID=finance-advisor
POS_TELEGRAM_BOT_FINANCE_DISPLAY_NAME="Finance Advisor"
TELEGRAM_BOT_FINANCE_TOKEN=<BotFather token>
TELEGRAM_BOT_FINANCE_WEBHOOK_SECRET=<independent random secret>
```

For a bot ID such as `daily-routine`, configuration uses uppercase with hyphens replaced by underscores: `POS_TELEGRAM_BOT_DAILY_ROUTINE_ACTOR_ID` and `TELEGRAM_BOT_DAILY_ROUTINE_TOKEN`.

Every actor referenced by a bot must also appear in `POS_ACTOR_IDS` on `cmd/core`. Webhook mode requires actor ID, token, and webhook secret; local polling requires actor ID and token. Tokens and secrets must never be committed.

Go commands do not load `.env` automatically. For a local shell session, export the ignored file before starting `core` and `gateway`:

```bash
set -a
source .env
set +a
```

## Local laptop mode: long polling

For a presentation, local testing, or personal use while the laptop is on, run real bots without a public domain, API Gateway, or webhook:

```bash
make compose-local-telegram-up
make compose-local-telegram-logs
```

This mode starts one long-polling `getUpdates` loop for every configured bot. It removes the current webhook before polling, preserves pending updates, and feeds every update through the same durable idempotency path as the webhook adapter. Only one delivery mode can consume a bot at a time: after returning to cloud, run `make telegram-webhooks` to re-register the HTTPS webhooks. Stopping the laptop stops incoming processing; Telegram retains pending updates until the next local polling session begins.

`POS_ALLOWED_PROVIDER_USER_IDS` is required in this mode. Set `POS_TELEGRAM_INGRESS_MODE=polling` only through the local Compose target; the target also forces `POS_DEV_GATEWAY_ENABLED=false`, verifies the bot identities at startup, and does not require webhook secrets.

If direct access to Telegram is unavailable from the laptop, connect a VPN that routes Docker traffic, or put an HTTP CONNECT proxy URL in `HTTPS_PROXY` in the ignored `.env`. The local Compose overlay forwards standard `HTTPS_PROXY`, `HTTP_PROXY`, and `NO_PROXY` variables to Gateway; proxy credentials must remain only in `.env`.

## Network requirement

The Gateway sends Telegram API requests in both modes, and local polling also receives updates through the same API. The laptop or cloud VM therefore needs outbound TCP 443 access to `api.telegram.org` (through its security-group egress rule and, for private subnets, NAT). Verify without putting a bot token on the command line:

```bash
curl -4 -fsS --connect-timeout 5 --max-time 15 -o /dev/null -w '%{http_code}\n' https://api.telegram.org/
```

Do not log raw Telegram transport errors: URL-bearing client errors can include a bot token in their request path. If such an error has reached a log sink, revoke and replace that bot token in BotFather before restarting the Gateway.

Leave `POS_HTTP_ADDR` empty to use the commands' distinct defaults (`:8080` for core and `:8081` for Gateway), or set it separately for each process.

## Webhooks

Each BotFather token gets a different URL on the same public HTTPS Gateway:

```text
https://<gateway-host>/telegram/webhook/chief
https://<gateway-host>/telegram/webhook/finance
https://<gateway-host>/telegram/webhook/routine
https://<gateway-host>/telegram/webhook/therapist
https://<gateway-host>/telegram/webhook/developer
```

When calling Telegram's `setWebhook`, use the matching bot token, URL, and `TELEGRAM_BOT_<ID>_WEBHOOK_SECRET`. Telegram returns that secret in the `X-Telegram-Bot-Api-Secret-Token` header; the per-bot handler rejects a secret belonging to another persona.

The repository can register all of them safely in one pass:

```bash
export POS_PUBLIC_GATEWAY_URL=https://agents.example.com
make telegram-webhooks
```

The command calls `getMe` first, then `setWebhook` with only `message` updates. Gateway can repeat the identity check at startup with `POS_TELEGRAM_VERIFY_ON_START=true` and rate-limits each bot/chat route independently.

## Routing guarantees

- Actor selection comes from server configuration, never user-controlled webhook JSON.
- Telegram message IDs are deduplicated within a specific bot account, so equal IDs received by two bots remain distinct messages.
- Outbound delivery selects the transport by both provider and bot account, ensuring the finance actor replies through the finance bot rather than whichever Telegram token was registered last.
- All bots may resolve to the same workspace and user while retaining distinct actor identity and conversation channel.
- The originating chat type and forum topic are persisted on the Run.
- Success, retry, failure, blocked, canceled, and approval-needed workflow states are delivered back through Gateway.
- Approval messages contain `/approve <run> <step> <token>`; the one-time token remains bound to the exact actor/tool/argument digest.

## Private and shared-group behavior

- In a private chat, a user talks to one explicit persona. Delegated intermediate opinions stay internal; the contacted bot returns the final synthesis.
- In a group or supergroup topic, `POS_TELEGRAM_GROUP_ROUTING=mentioned` is the default: only the bot explicitly mentioned by username, or the bot whose message is replied to, receives the update. This prevents five personas from responding to one ordinary group message. `POS_TELEGRAM_GROUP_ROUTING=all` is an explicit discussion-room mode in which every bot receives every eligible group update.
- Add every participating bot to the group and keep BotFather Privacy Mode enabled when using `mentioned` routing. Mention `@bot_username` or reply to that bot to address it.
- Telegram `message_thread_id` is preserved for forum topics, so all opinions and the synthesis return to the same topic.
- A bot cannot initiate a private conversation until the user has started it. Scheduled proactive messages therefore require the user to start each persona expected to contact them privately.

## Model and platform limits

The full durable routing/callback loop and model-backed worker are implemented. Until an LLM provider is configured, persona opinion text remains a token-free structural placeholder. Telegram does not expose “user opened the app” presence to bots, so a routine cannot literally start 30 minutes after that event; use a fixed schedule or 30 minutes after the first message observed that day.
