package notifyconfig

import (
	_ "embed"
	"strings"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
)

//go:embed example.cue
var exampleSrc string

func TestExampleUnifies(t *testing.T) {
	src := schemaSrc + "\n" + strings.TrimPrefix(exampleSrc, "package notifyconfig\n")
	ctx := cuecontext.New()
	v := ctx.CompileString(src, cue.Filename("notifyconfig.cue"))
	if err := v.Err(); err != nil {
		t.Fatal(err)
	}
	ex := v.LookupPath(cue.ParsePath("example"))
	cfg, err := decodeConfig(ex)
	if err != nil {
		t.Fatal(err)
	}
	bot, ok := cfg.Bots["alpha"]
	if !ok || bot.ID != "alpha" || bot.Transport != "telegram" || bot.TokenEnv != "TELEGRAM_BOT_TOKEN" {
		t.Fatalf("bot %+v", bot)
	}
	ch, ok := cfg.Channels["devs"]
	if !ok || ch.ID != "devs" || ch.Bot != "alpha" || ch.ChatID != "-100" {
		t.Fatalf("channel %+v", ch)
	}
	if len(cfg.Routes) != 1 {
		t.Fatalf("routes %d", len(cfg.Routes))
	}
	rt := cfg.Routes[0]
	if rt.Channel != "devs" || rt.RefsOmitted || rt.Image {
		t.Fatalf("route %+v", rt)
	}
	if len(rt.Except) != 0 {
		t.Fatalf("filter %+v", rt)
	}
	body := []byte(`{"repository":{"full_name":"other/repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || got[0].Channel != "devs" {
		t.Fatalf("dest %+v", got)
	}
	if len(rt.Events) != 2 || rt.Events[0] != "push" || rt.Events[1] != "ping" {
		t.Fatalf("events %v", rt.Events)
	}
	if len(rt.Refs) != 2 || rt.Refs[0].Kind != "branch" || rt.Refs[0].Name != "main" || rt.Refs[1].Kind != "tag" || rt.Refs[1].Name != "*" {
		t.Fatalf("refs %+v", rt.Refs)
	}
}

func TestLoadRejectsBadTransport(t *testing.T) {
	const doc = `
bots: alpha: {
	transport: "slack"
	token_env: "TELEGRAM_BOT_TOKEN"
}
channels: devs: {
	bot: "alpha"
	chat_id: "-100"
}
routes: [{
	events: ["push"]
	channel: "devs"
}]
`
	cfg, err := Load([]byte(doc))
	if err == nil {
		t.Fatal("slack transport accepted")
	}
	if len(cfg.Bots) != 0 || len(cfg.Routes) != 0 {
		t.Fatalf("partial %+v", cfg)
	}
}

func TestLoadRejectsUnknownChannel(t *testing.T) {
	const doc = `
bots: alpha: {
	transport: "telegram"
	token_env: "TELEGRAM_BOT_TOKEN"
}
channels: devs: {
	bot: "alpha"
	chat_id: "-100"
}
routes: [{
	events: ["push"]
	channel: "nope"
}]
`
	cfg, err := Load([]byte(doc))
	if err == nil {
		t.Fatal("unknown channel accepted")
	}
	if len(cfg.Bots) != 0 || len(cfg.Routes) != 0 {
		t.Fatalf("partial %+v", cfg)
	}
}

func TestOnlyDoesNotLoad(t *testing.T) {
	const doc = `
bots: alpha: {
	transport: "telegram"
	token_env: "TELEGRAM_BOT_TOKEN"
}
channels: devs: {
	bot: "alpha"
	chat_id: "-100"
}
routes: [{
	only: ["example/repo"]
	events: ["push"]
	channel: "devs"
}]
`
	cfg, err := Load([]byte(doc))
	if err == nil {
		t.Fatal("only accepted")
	}
	if len(cfg.Bots) != 0 || len(cfg.Routes) != 0 {
		t.Fatalf("partial %+v", cfg)
	}
}

func TestReposDoesNotLoad(t *testing.T) {
	const doc = `
bots: alpha: {
	transport: "telegram"
	token_env: "TELEGRAM_BOT_TOKEN"
}
channels: devs: {
	bot: "alpha"
	chat_id: "-100"
}
routes: [{
	repos: ["example/repo"]
	events: ["push"]
	channel: "devs"
}]
`
	cfg, err := Load([]byte(doc))
	if err == nil {
		t.Fatal("repos accepted")
	}
	if len(cfg.Bots) != 0 || len(cfg.Routes) != 0 {
		t.Fatalf("partial %+v", cfg)
	}
}
