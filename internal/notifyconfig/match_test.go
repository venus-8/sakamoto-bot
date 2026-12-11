package notifyconfig

import (
	"testing"
)

const twoRoutes = `
bots: dev: {
	transport: "telegram"
	token_env: "DEV_TOKEN"
}
bots: ops: {
	transport: "telegram"
	token_env: "OPS_TOKEN"
}
channels: developers: {
	bot: "dev"
	chat_id: "-100"
}
channels: devops: {
	bot: "ops"
	chat_id: "-200"
}
routes: [
	{
		events: ["push"]
		refs: [{kind: "branch", name: "main"}, {kind: "tag", name: "*"}]
		channel: "developers"
	},
	{
		events: ["push"]
		refs: [{kind: "tag", name: "*"}]
		channel: "devops"
	},
]
`

func loadDoc(t *testing.T, doc string) Config {
	t.Helper()
	cfg, err := Load([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func channelsOf(dests []Destination) []string {
	out := make([]string, len(dests))
	for i, d := range dests {
		out[i] = d.Channel
	}
	return out
}

func TestTagPushTwoChannels(t *testing.T) {
	cfg := loadDoc(t, twoRoutes)
	body := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/tags/v1.2.3"}`)
	got := channelsOf(cfg.Destinations("push", body))
	if len(got) != 2 || got[0] != "developers" || got[1] != "devops" {
		t.Fatalf("channels %v", got)
	}
}

func TestMainPushMatchesFirstOnly(t *testing.T) {
	cfg := loadDoc(t, twoRoutes)
	body := []byte(`{"repository":{"full_name":"Example/Repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || got[0].Channel != "developers" || got[0].ChatID != "-100" || got[0].TokenEnv != "DEV_TOKEN" {
		t.Fatalf("dest %+v", got)
	}
}

func TestOtherRepoMatches(t *testing.T) {
	cfg := loadDoc(t, twoRoutes)
	body := []byte(`{"repository":{"full_name":"other/repo"},"ref":"refs/tags/v1"}`)
	got := channelsOf(cfg.Destinations("push", body))
	if len(got) != 2 || got[0] != "developers" || got[1] != "devops" {
		t.Fatalf("channels %v", got)
	}
}

func TestSameChannelSendsOnce(t *testing.T) {
	cfg := loadDoc(t, twoRoutes)
	cfg.Routes[1].Channel = "developers"
	body := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/tags/v1"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || got[0].Channel != "developers" || got[0].ChatID != "-100" {
		t.Fatalf("dest %+v", got)
	}
}

func TestRefRules(t *testing.T) {
	const doc = `
bots: alpha: {
	transport: "telegram"
	token_env: "DEV_TOKEN"
}
channels: all: {
	bot: "alpha"
	chat_id: "-100"
}
channels: tagged: {
	bot: "alpha"
	chat_id: "-200"
}
channels: none: {
	bot: "alpha"
	chat_id: "-300"
}
routes: [
	{
		events: ["push", "ping"]
		channel: "all"
	},
	{
		events: ["push", "ping"]
		refs: [{kind: "tag", name: "*"}]
		channel: "tagged"
	},
	{
		events: ["push", "ping"]
		refs: []
		channel: "none"
	},
]
`
	cfg := loadDoc(t, doc)
	if !cfg.Routes[0].RefsOmitted || cfg.Routes[1].RefsOmitted || cfg.Routes[2].RefsOmitted {
		t.Fatalf("omitted flags %+v %+v %+v", cfg.Routes[0].RefsOmitted, cfg.Routes[1].RefsOmitted, cfg.Routes[2].RefsOmitted)
	}

	ping := []byte(`{"repository":{"full_name":"example/repo"}}`)
	if got := channelsOf(cfg.Destinations("ping", ping)); len(got) != 1 || got[0] != "all" {
		t.Fatalf("ping %v", got)
	}

	other := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/pull/1/head"}`)
	if got := channelsOf(cfg.Destinations("push", other)); len(got) != 1 || got[0] != "all" {
		t.Fatalf("other ref %v", got)
	}

	feature := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/heads/feature/x"}`)
	if got := cfg.Destinations("push", feature); len(got) != 1 || got[0].Channel != "all" {
		t.Fatalf("feature %v", channelsOf(got))
	}

	if got := cfg.Destinations("Push", ping); len(got) != 0 {
		t.Fatalf("event case %v", channelsOf(got))
	}

	slash := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/tags/release/1.2"}`)
	if got := channelsOf(cfg.Destinations("push", slash)); len(got) != 2 || got[0] != "all" || got[1] != "tagged" {
		t.Fatalf("slash tag %v", got)
	}
}

func templateDoc(templateLine string) string {
	return `
bots: alpha: {
	transport: "telegram"
	token_env: "DEV_TOKEN"
}
channels: devs: {
	bot: "alpha"
	chat_id: "-100"
}
routes: [{
	events: ["push"]
	channel: "devs"
` + templateLine + `
}]
`
}

func TestOmittedTemplateIsCard(t *testing.T) {
	cfg := loadDoc(t, templateDoc(""))
	body := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || got[0].Template != "card" {
		t.Fatalf("dest %+v", got)
	}
}

func TestExplicitTemplateCard(t *testing.T) {
	cfg := loadDoc(t, templateDoc(`template: "card"`))
	body := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || got[0].Template != "card" {
		t.Fatalf("dest %+v", got)
	}
}

func filterDoc(filterLine string) string {
	return `
bots: alpha: {
	transport: "telegram"
	token_env: "DEV_TOKEN"
}
channels: devs: {
	bot: "alpha"
	chat_id: "-100"
}
routes: [{
	` + filterLine + `
	events: ["push"]
	refs: [{kind: "branch", name: "main"}]
	channel: "devs"
}]
`
}

func TestOmittedFilterMatchesOtherRepo(t *testing.T) {
	cfg := loadDoc(t, filterDoc(""))
	if len(cfg.Routes[0].Except) != 0 {
		t.Fatalf("filter %+v", cfg.Routes[0])
	}
	body := []byte(`{"repository":{"full_name":"other/repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || got[0].Channel != "devs" {
		t.Fatalf("dest %+v", got)
	}
}

func TestExceptSkipsNamedRepo(t *testing.T) {
	cfg := loadDoc(t, filterDoc(`except: ["example/repo"]`))
	named := []byte(`{"repository":{"full_name":"Example/Repo"},"ref":"refs/heads/main"}`)
	if got := cfg.Destinations("push", named); len(got) != 0 {
		t.Fatalf("named %+v", got)
	}
	other := []byte(`{"repository":{"full_name":"other/repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", other)
	if len(got) != 1 || got[0].Channel != "devs" {
		t.Fatalf("other %+v", got)
	}
}

func TestEmptyExceptMatchesOtherRepo(t *testing.T) {
	cfg := loadDoc(t, filterDoc(`except: []`))
	if len(cfg.Routes[0].Except) != 0 {
		t.Fatalf("except %+v", cfg.Routes[0])
	}
	body := []byte(`{"repository":{"full_name":"other/repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || got[0].Channel != "devs" {
		t.Fatalf("dest %+v", got)
	}
}

func TestEmptyRepositoryNameMatchesNothing(t *testing.T) {
	cases := []struct {
		line string
		hit  string
	}{
		{line: ``, hit: "example/repo"},
		{line: `except: ["example/repo"]`, hit: "other/repo"},
	}
	empty := []byte(`{"repository":{"full_name":""},"ref":"refs/heads/main"}`)
	for _, tc := range cases {
		cfg := loadDoc(t, filterDoc(tc.line))
		if got := cfg.Destinations("push", empty); len(got) != 0 {
			t.Fatalf("%q empty %+v", tc.line, got)
		}
		hit := []byte(`{"repository":{"full_name":"` + tc.hit + `"},"ref":"refs/heads/main"}`)
		got := cfg.Destinations("push", hit)
		if len(got) != 1 || got[0].Channel != "devs" {
			t.Fatalf("%q hit %+v", tc.line, got)
		}
	}
}

func TestTemplateNopeDoesNotLoad(t *testing.T) {
	cfg, err := Load([]byte(templateDoc(`template: "nope"`)))
	if err == nil {
		t.Fatal("template nope accepted")
	}
	if len(cfg.Bots) != 0 || len(cfg.Routes) != 0 {
		t.Fatalf("partial %+v", cfg)
	}
}

func TestOmittedImageIsFalse(t *testing.T) {
	cfg := loadDoc(t, templateDoc(""))
	if cfg.Routes[0].Image {
		t.Fatalf("route %+v", cfg.Routes[0])
	}
	body := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || got[0].Image {
		t.Fatalf("dest %+v", got)
	}
}

func TestImageTrue(t *testing.T) {
	cfg := loadDoc(t, templateDoc("image: true"))
	if !cfg.Routes[0].Image {
		t.Fatalf("route %+v", cfg.Routes[0])
	}
	body := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || !got[0].Image {
		t.Fatalf("dest %+v", got)
	}
}

func TestImageFalse(t *testing.T) {
	cfg := loadDoc(t, templateDoc("image: false"))
	if cfg.Routes[0].Image {
		t.Fatalf("route %+v", cfg.Routes[0])
	}
	body := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || got[0].Image {
		t.Fatalf("dest %+v", got)
	}
}

func TestImageYesDoesNotLoad(t *testing.T) {
	cfg, err := Load([]byte(templateDoc(`image: "yes"`)))
	if err == nil {
		t.Fatal("image yes accepted")
	}
	if len(cfg.Bots) != 0 || len(cfg.Routes) != 0 {
		t.Fatalf("partial %+v", cfg)
	}
}

func imageOrderDoc(first, second string) string {
	return `
bots: alpha: {
	transport: "telegram"
	token_env: "DEV_TOKEN"
}
channels: devs: {
	bot: "alpha"
	chat_id: "-100"
}
routes: [
	{
		events: ["push"]
		channel: "devs"
		` + first + `
	},
	{
		events: ["push"]
		channel: "devs"
		` + second + `
	},
]
`
}

func TestLaterImageTrueDoesNotReplace(t *testing.T) {
	cfg := loadDoc(t, imageOrderDoc("", "image: true"))
	body := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || got[0].Image {
		t.Fatalf("dest %+v", got)
	}
}

func TestFirstImageTrueWins(t *testing.T) {
	cfg := loadDoc(t, imageOrderDoc("image: true", ""))
	body := []byte(`{"repository":{"full_name":"example/repo"},"ref":"refs/heads/main"}`)
	got := cfg.Destinations("push", body)
	if len(got) != 1 || !got[0].Image {
		t.Fatalf("dest %+v", got)
	}
}
