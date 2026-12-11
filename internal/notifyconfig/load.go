// Package notifyconfig loads the CUE route document and matches a delivery.
package notifyconfig

import (
	_ "embed"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
)

//go:embed schema.cue
var schemaSrc string

// Config is the concrete route document the router uses.
// Token values are not stored here; token_env is the variable name.
type Config struct {
	Bots     map[string]Bot     `json:"bots"`
	Channels map[string]Channel `json:"channels"`
	Routes   []Route            `json:"routes"`
}

// Bot is one sender. Transport is telegram; the schema rejects any other value.
type Bot struct {
	ID        string `json:"id"`
	Transport string `json:"transport"`
	TokenEnv  string `json:"token_env"`
}

// Channel is one chat on a bot.
type Channel struct {
	ID     string `json:"id"`
	Bot    string `json:"bot"`
	ChatID string `json:"chat_id"`
}

// Route is one filter. RefsOmitted is true when the document does not set refs.
// A present empty refs list matches nothing. Load sets RefsOmitted;
// a hand-built Config must set it too.
// Template is the document value after the schema default, which is card.
// Image is the document value after the schema default, which is false.
type Route struct {
	Except      []string `json:"except"`
	Events      []string `json:"events"`
	Refs        []Ref    `json:"refs"`
	RefsOmitted bool     `json:"-"`
	Channel     string   `json:"channel"`
	Template    string   `json:"template"`
	Image       bool     `json:"image"`
}

// Ref is one branch or tag name. Name "*" matches every name of that kind.
type Ref struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// Load compiles text as a CUE config value and unifies it with #Config.
// text is the value (bots, channels, routes). It must not reference schema definitions.
// The error may quote the document; the caller prints NOTIFY_CONFIG and not the error.
func Load(text []byte) (Config, error) {
	ctx := cuecontext.New()
	schema := ctx.CompileString(schemaSrc, cue.Filename("schema.cue"))
	if err := schema.Err(); err != nil {
		return Config{}, err
	}
	spec := schema.LookupPath(cue.MakePath(cue.Def("Config")))
	if err := spec.Err(); err != nil {
		return Config{}, err
	}
	user := ctx.CompileBytes(text, cue.Filename("notify.cue"))
	if err := user.Err(); err != nil {
		return Config{}, err
	}
	return decodeConfig(spec.Unify(user))
}

func decodeConfig(v cue.Value) (Config, error) {
	if err := v.Err(); err != nil {
		return Config{}, err
	}
	if err := v.Validate(cue.Concrete(true), cue.Final()); err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := v.LookupPath(cue.ParsePath("bots")).Decode(&cfg.Bots); err != nil {
		return Config{}, err
	}
	if err := v.LookupPath(cue.ParsePath("channels")).Decode(&cfg.Channels); err != nil {
		return Config{}, err
	}
	routes := v.LookupPath(cue.ParsePath("routes"))
	iter, err := routes.List()
	if err != nil {
		return Config{}, err
	}
	for iter.Next() {
		rv := iter.Value()
		var rt Route
		if err := rv.Decode(&rt); err != nil {
			return Config{}, err
		}
		present, err := fieldPresent(rv, "refs")
		if err != nil {
			return Config{}, err
		}
		rt.RefsOmitted = !present
		if rt.RefsOmitted {
			rt.Refs = nil
		}
		cfg.Routes = append(cfg.Routes, rt)
	}
	return cfg, nil
}

// fieldPresent reports whether name is a set field. An omitted optional field is absent.
func fieldPresent(v cue.Value, name string) (bool, error) {
	it, err := v.Fields()
	if err != nil {
		return false, err
	}
	for it.Next() {
		if it.Selector().String() == name {
			return true, nil
		}
	}
	return false, nil
}
