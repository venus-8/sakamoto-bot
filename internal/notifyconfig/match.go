package notifyconfig

import (
	"encoding/json"
	"strings"
)

// Destination is one send. Destinations are unique by (TokenEnv, ChatID).
// Channel, Template, and Image are the first matching route's. A later route
// with the same token env and chat id does not replace them.
type Destination struct {
	Channel  string
	TokenEnv string
	ChatID   string
	Template string
	Image    bool
}

// Destinations returns send targets for one delivery, in route order.
// body is read only for repository.full_name and ref.
// No match, including an empty route list, returns nil.
func (c Config) Destinations(event string, body []byte) []Destination {
	repo, ref := DeliveryFacts(body)
	var out []Destination
	seen := make(map[[2]string]struct{})
	for _, route := range c.Routes {
		if !matchRepo(route, repo) || !matchEvent(route, event) || !matchRef(route, ref) {
			continue
		}
		ch, ok := c.Channels[route.Channel]
		if !ok {
			continue
		}
		bot, ok := c.Bots[ch.Bot]
		if !ok {
			continue
		}
		key := [2]string{bot.TokenEnv, ch.ChatID}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, Destination{
			Channel:  route.Channel,
			TokenEnv: bot.TokenEnv,
			ChatID:   ch.ChatID,
			Template: route.Template,
			Image:    route.Image,
		})
	}
	return out
}

// DeliveryFacts reads repository.full_name and the raw ref.
// A body that does not parse yields empty strings.
func DeliveryFacts(body []byte) (repo, ref string) {
	var p struct {
		Ref        string `json:"ref"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	_ = json.Unmarshal(body, &p)
	return p.Repository.FullName, p.Ref
}

// matchRepo: an empty repository name matches nothing.
// The route matches every non-empty name unless except names it.
// Omitted or empty except matches every non-empty name.
func matchRepo(route Route, repo string) bool {
	if repo == "" {
		return false
	}
	for _, name := range route.Except {
		if strings.EqualFold(name, repo) {
			return false
		}
	}
	return true
}

func matchEvent(route Route, event string) bool {
	if len(route.Events) == 0 || event == "" {
		return false
	}
	for _, name := range route.Events {
		if name == event {
			return true
		}
	}
	return false
}

// matchRef: omitted refs match every delivery that already matched repo and event.
// A listed ref matches refs/heads/<name> (branch) or refs/tags/<name> (tag).
// Any other ref, or no ref, matches only a route that omits refs.
func matchRef(route Route, ref string) bool {
	if route.RefsOmitted {
		return true
	}
	kind, name, ok := parseRef(ref)
	if !ok {
		return false
	}
	for _, want := range route.Refs {
		if want.Kind != kind {
			continue
		}
		if want.Name == "*" || want.Name == name {
			return true
		}
	}
	return false
}

// parseRef splits a GitHub ref. The name may contain slashes.
// refs/heads/<name> is branch, refs/tags/<name> is tag.
func parseRef(ref string) (kind, name string, ok bool) {
	const (
		heads = "refs/heads/"
		tags  = "refs/tags/"
	)
	switch {
	case strings.HasPrefix(ref, heads):
		kind, name = "branch", ref[len(heads):]
	case strings.HasPrefix(ref, tags):
		kind, name = "tag", ref[len(tags):]
	default:
		return "", "", false
	}
	if name == "" {
		return "", "", false
	}
	return kind, name, true
}
