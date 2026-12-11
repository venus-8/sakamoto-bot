package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validDoc = `
bots: alpha: {
	transport: "telegram"
	token_env: "TELEGRAM_BOT_TOKEN"
}
channels: devs: {
	bot: "alpha"
	chat_id: "-100"
}
routes: [{
	events: ["push", "ping"]
	refs: [{kind: "branch", name: "main"}, {kind: "tag", name: "*"}]
	channel: "devs"
}]
`

func setBase(t *testing.T) {
	t.Helper()
	t.Setenv(EnvNotifyConfig, validDoc)
	t.Setenv(EnvNotifyConfigFile, "")
	t.Setenv(EnvGitHubWebhookSecret, "secret")
	t.Setenv("TELEGRAM_BOT_TOKEN", "token")
	t.Setenv(EnvListenAddr, "")
	t.Setenv(EnvTelegramAPIBase, "")
	t.Setenv(EnvLogLevel, "")
	t.Setenv("TELEGRAM_CHAT_ID", "999")
}

func TestFromEnv(t *testing.T) {
	t.Run("missing config", func(t *testing.T) {
		setBase(t)
		t.Setenv(EnvNotifyConfig, "")
		t.Setenv(EnvNotifyConfigFile, "")
		cfg, missing := FromEnv()
		if missing != EnvNotifyConfig || cfg.GitHubWebhookSecret != "" || cfg.Tokens != nil {
			t.Fatalf("missing %q", missing)
		}
	})
	t.Run("invalid config does not echo the body", func(t *testing.T) {
		setBase(t)
		t.Setenv(EnvNotifyConfig, "bots: alpha: {\n\ttransport: \"slack\"\n\ttoken_env: \"SUPER_SECRET_VALUE\"\n}\n")
		_, missing := FromEnv()
		if missing != EnvNotifyConfig || strings.Contains(missing, "SUPER_SECRET_VALUE") {
			t.Fatalf("missing %q", missing)
		}
	})
	t.Run("missing secret", func(t *testing.T) {
		setBase(t)
		t.Setenv(EnvGitHubWebhookSecret, "")
		_, missing := FromEnv()
		if missing != EnvGitHubWebhookSecret {
			t.Fatalf("missing %q", missing)
		}
	})
	t.Run("missing token env", func(t *testing.T) {
		setBase(t)
		t.Setenv("TELEGRAM_BOT_TOKEN", "")
		_, missing := FromEnv()
		if missing != "TELEGRAM_BOT_TOKEN" {
			t.Fatalf("missing %q", missing)
		}
	})
	t.Run("first missing token env follows bot id", func(t *testing.T) {
		setBase(t)
		t.Setenv(EnvNotifyConfig, `
bots: b: { transport: "telegram", token_env: "B_TOKEN" }
bots: a: { transport: "telegram", token_env: "A_TOKEN" }
channels: bch: { bot: "b", chat_id: "2" }
channels: ach: { bot: "a", chat_id: "1" }
routes: []
`)
		t.Setenv("A_TOKEN", "")
		t.Setenv("B_TOKEN", "")
		_, missing := FromEnv()
		if missing != "A_TOKEN" {
			t.Fatalf("missing %q", missing)
		}
		t.Setenv("A_TOKEN", "set")
		_, missing = FromEnv()
		if missing != "B_TOKEN" {
			t.Fatalf("second missing %q", missing)
		}
	})
	t.Run("bad log level", func(t *testing.T) {
		setBase(t)
		t.Setenv(EnvLogLevel, "loud")
		_, missing := FromEnv()
		if missing != EnvLogLevel {
			t.Fatalf("missing %q", missing)
		}
	})
	t.Run("defaults", func(t *testing.T) {
		setBase(t)
		cfg, missing := FromEnv()
		if missing != "" {
			t.Fatal(missing)
		}
		if cfg.ListenAddr != DefaultListenAddr || cfg.TelegramAPIBase != DefaultTelegramAPIBase {
			t.Fatalf("defaults: %+v", cfg.ListenAddr)
		}
		if cfg.Level != slog.LevelInfo {
			t.Fatalf("level %v", cfg.Level)
		}
		if cfg.GitHubWebhookSecret != "secret" || cfg.Tokens["TELEGRAM_BOT_TOKEN"] != "token" {
			t.Fatal("secret or token")
		}
		if cfg.Notify.Channels["devs"].ChatID != "-100" {
			t.Fatalf("chat %s", cfg.Notify.Channels["devs"].ChatID)
		}
		if len(cfg.Notify.Routes) != 1 || cfg.Notify.Routes[0].RefsOmitted || len(cfg.Notify.Routes[0].Refs) != 2 {
			t.Fatalf("routes %+v", cfg.Notify.Routes)
		}
	})
	t.Run("overrides", func(t *testing.T) {
		setBase(t)
		t.Setenv(EnvListenAddr, ":9090")
		t.Setenv(EnvTelegramAPIBase, "http://127.0.0.1:1")
		t.Setenv(EnvLogLevel, "debug")
		cfg, missing := FromEnv()
		if missing != "" {
			t.Fatal(missing)
		}
		if cfg.ListenAddr != ":9090" || cfg.TelegramAPIBase != "http://127.0.0.1:1" || cfg.Level != slog.LevelDebug {
			t.Fatalf("overrides addr %s level %v", cfg.ListenAddr, cfg.Level)
		}
	})
	t.Run("warn and error", func(t *testing.T) {
		setBase(t)
		t.Setenv(EnvLogLevel, "warn")
		cfg, missing := FromEnv()
		if missing != "" || cfg.Level != slog.LevelWarn {
			t.Fatalf("warn missing %q level %v", missing, cfg.Level)
		}
		t.Setenv(EnvLogLevel, "error")
		cfg, missing = FromEnv()
		if missing != "" || cfg.Level != slog.LevelError {
			t.Fatalf("error missing %q level %v", missing, cfg.Level)
		}
	})
	t.Run("file", func(t *testing.T) {
		setBase(t)
		dir := t.TempDir()
		path := filepath.Join(dir, "notify.cue")
		if err := os.WriteFile(path, []byte(validDoc), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv(EnvNotifyConfig, "")
		t.Setenv(EnvNotifyConfigFile, path)
		cfg, missing := FromEnv()
		if missing != "" || len(cfg.Notify.Routes) != 1 {
			t.Fatalf("missing %q routes %d", missing, len(cfg.Notify.Routes))
		}
	})
	t.Run("inline wins over a missing file", func(t *testing.T) {
		setBase(t)
		t.Setenv(EnvNotifyConfigFile, filepath.Join(t.TempDir(), "missing.cue"))
		cfg, missing := FromEnv()
		if missing != "" || cfg.Tokens["TELEGRAM_BOT_TOKEN"] != "token" {
			t.Fatalf("missing %q", missing)
		}
	})
	t.Run("unreadable file", func(t *testing.T) {
		setBase(t)
		t.Setenv(EnvNotifyConfig, "")
		t.Setenv(EnvNotifyConfigFile, filepath.Join(t.TempDir(), "missing.cue"))
		_, missing := FromEnv()
		if missing != EnvNotifyConfig {
			t.Fatalf("missing %q", missing)
		}
	})
}
