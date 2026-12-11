// Package config reads process settings from the environment.
package config

import (
	"log/slog"
	"os"
	"sort"

	"service/internal/notifyconfig"
)

const (
	// EnvNotifyConfig is the CUE document. Never log it.
	EnvNotifyConfig = "NOTIFY_CONFIG"
	// EnvNotifyConfigFile is a path to the CUE document, used when EnvNotifyConfig is empty.
	EnvNotifyConfigFile = "NOTIFY_CONFIG_FILE"
	// EnvGitHubWebhookSecret is the HMAC key for X-Hub-Signature-256. Never log it.
	EnvGitHubWebhookSecret = "GITHUB_WEBHOOK_SECRET"
	// EnvListenAddr is the HTTP listen address.
	EnvListenAddr = "LISTEN_ADDR"
	// EnvTelegramAPIBase is the Bot API origin for every Telegram bot, overridable in tests.
	EnvTelegramAPIBase = "TELEGRAM_API_BASE"
	// EnvLogLevel is debug, info, warn, or error.
	EnvLogLevel = "LOG_LEVEL"

	// DefaultListenAddr is used when LISTEN_ADDR is empty.
	DefaultListenAddr = ":8080"
	// DefaultTelegramAPIBase is the public Bot API origin.
	DefaultTelegramAPIBase = "https://api.telegram.org"
)

// Config is the process settings. Tokens and the webhook secret must not be logged.
type Config struct {
	GitHubWebhookSecret string
	ListenAddr          string
	TelegramAPIBase     string
	Level               slog.Level
	Notify              notifyconfig.Config
	Tokens              map[string]string
}

// FromEnv reads the environment. missing is the name to print, and nothing else.
// On missing, cfg is zero. Order: invalid LOG_LEVEL, then the notify document
// (NOTIFY_CONFIG), then the webhook secret, then bot token_env names sorted by bot id.
// TELEGRAM_CHAT_ID is not read.
func FromEnv() (Config, string) {
	level, ok := parseLevel(os.Getenv(EnvLogLevel))
	if !ok {
		return Config{}, EnvLogLevel
	}
	notify, missing := loadNotify()
	if missing != "" {
		return Config{}, missing
	}
	secret := os.Getenv(EnvGitHubWebhookSecret)
	if secret == "" {
		return Config{}, EnvGitHubWebhookSecret
	}
	tokens, missing := resolveTokens(notify)
	if missing != "" {
		return Config{}, missing
	}
	addr := os.Getenv(EnvListenAddr)
	if addr == "" {
		addr = DefaultListenAddr
	}
	base := os.Getenv(EnvTelegramAPIBase)
	if base == "" {
		base = DefaultTelegramAPIBase
	}
	return Config{
		GitHubWebhookSecret: secret,
		ListenAddr:          addr,
		TelegramAPIBase:     base,
		Level:               level,
		Notify:              notify,
		Tokens:              tokens,
	}, ""
}

func parseLevel(s string) (slog.Level, bool) {
	switch s {
	case "":
		return slog.LevelInfo, true
	case "debug":
		return slog.LevelDebug, true
	case "info":
		return slog.LevelInfo, true
	case "warn":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	default:
		return 0, false
	}
}

// loadNotify uses NOTIFY_CONFIG when it is non-empty, otherwise NOTIFY_CONFIG_FILE.
// Any failure reports EnvNotifyConfig so the document and the cue error stay off stderr.
func loadNotify() (notifyconfig.Config, string) {
	text := os.Getenv(EnvNotifyConfig)
	if text == "" {
		path := os.Getenv(EnvNotifyConfigFile)
		if path == "" {
			return notifyconfig.Config{}, EnvNotifyConfig
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return notifyconfig.Config{}, EnvNotifyConfig
		}
		text = string(b)
	}
	cfg, err := notifyconfig.Load([]byte(text))
	if err != nil {
		return notifyconfig.Config{}, EnvNotifyConfig
	}
	return cfg, ""
}

// resolveTokens reads each bot token_env. Bots are ordered by id so the first
// missing name is stable. A repeated token_env is read once.
func resolveTokens(n notifyconfig.Config) (map[string]string, string) {
	ids := make([]string, 0, len(n.Bots))
	for id := range n.Bots {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	tokens := make(map[string]string)
	for _, id := range ids {
		name := n.Bots[id].TokenEnv
		if _, ok := tokens[name]; ok {
			continue
		}
		val := os.Getenv(name)
		if val == "" {
			return nil, name
		}
		tokens[name] = val
	}
	return tokens, ""
}
