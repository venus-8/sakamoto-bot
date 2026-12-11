# sakamoto-bot

## Why

A bot that receives GitHub webhook notifications and delivers them to Telegram, with complex routing: one CUE document decides, per event, repository and ref, which channel gets each delivery.

## Requirements

- Go version in `version.txt` (must match the `go` line in `go.mod`)
- A Telegram bot token for each bot named in the CUE document
- A GitHub webhook secret shared with the GitHub App or repository hook

## Environment

| Name | Required | Notes |
|---|---|---|
| `NOTIFY_CONFIG` | one of this or the file | Inline CUE document |
| `NOTIFY_CONFIG_FILE` | one of this or the inline document | Path to a CUE document |
| `GITHUB_WEBHOOK_SECRET` | yes | HMAC key for `X-Hub-Signature-256` |
| `LISTEN_ADDR` | no | Default `:8080` |
| `TELEGRAM_API_BASE` | no | Default `https://api.telegram.org` |
| `LOG_LEVEL` | no | Default `info`; `debug` `info` `warn` `error` |

Each bot's `token_env` in the CUE document must be set and non-empty in the process environment. Missing or invalid required env prints that name only and exits non-zero.

Copy `.env.example` and fill values.

## Run

```sh
go build -race -o bin/sakamoto-bot ./cmd/sakamoto-bot
./bin/sakamoto-bot
```

- `GET /healthz` → `200`, body `ok`
- `POST /hooks/github` → one GitHub delivery

## Build

```sh
docker build \
  --build-arg GO_VERSION="$(tr -d '[:space:]' < version.txt)" \
  --build-arg BIN=sakamoto-bot \
  --build-arg BUILD_ID=local \
  --build-arg CI_COMMIT_SHORT_SHA="$(git rev-parse --short=7 HEAD)" \
  --build-arg CI_COMMIT_REF_NAME="$(git rev-parse --abbrev-ref HEAD)" \
  --build-arg CI_COMMIT_TIMESTAMP="$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  -t sakamoto-bot:local .
```

Run it in this directory. `Dockerfile` builds a static binary. Build-args have no defaults: every one above is required. The bot token is not a build-arg.

## Tests

```sh
go test -race ./...
```

Tests are hermetic (`httptest`, no live network).
