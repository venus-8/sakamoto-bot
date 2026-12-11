package githubhook

import (
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strings"
	"unicode/utf8"

	"service/internal/transport"
)

const (
	// MaxTextRunes is the cap for one HTML document.
	// The footer is always reserved. The img is reserved only when it is present.
	MaxTextRunes = 4000

	placeholderSrc = "tg://photo?id=placeholder"
	footerTag      = "<footer>Sent via sakamoto-bot</footer>"
	avatarHost     = "avatars.githubusercontent.com"
)

type payload struct {
	Action     string `json:"action"`
	Ref        string `json:"ref"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	Sender struct {
		Login     string `json:"login"`
		AvatarURL string `json:"avatar_url"`
	} `json:"sender"`
	Pusher struct {
		Name string `json:"name"`
	} `json:"pusher"`
	HeadCommit struct {
		URL    string `json:"url"`
		Author struct {
			Username string `json:"username"`
		} `json:"author"`
	} `json:"head_commit"`
}

// Message builds one HTML document for sendRichMessage.
// image false: the paragraphs, then the footer. No img. AvatarURL is empty. Placeholder is false.
// The rune cap reserves only the footer. An empty paragraph section is the footer alone.
// image true: the img, the paragraphs, then the footer.
// AvatarURL is set only when sender.avatar_url is https and the host is avatars.githubusercontent.com.
// Otherwise Placeholder is true and the src is the placeholder photo.
// The rune cap reserves the img and the footer, so neither is dropped.
// Dynamic text is escaped. The raw JSON is not included. Field values are single-line.
// Push with a heads or tags ref uses the branch or tag lines.
// Any other event, and a push whose ref is not a branch or a tag, uses the event lines.
func Message(event string, body []byte, image bool) transport.Message {
	var p payload
	_ = json.Unmarshal(body, &p)
	var b strings.Builder
	if kind, name, ok := parseRef(p.Ref); event == "push" && ok {
		writePush(&b, p, kind, name)
	} else {
		writeOther(&b, event, p)
	}
	src := ""
	if image {
		src = avatarSrc(p.Sender.AvatarURL)
	}
	return renderCard(src, b.String(), image)
}

// renderCard joins the paragraphs and the footer.
// image true prefixes the img. An empty paragraph section is then the img plus the footer.
// image false has no img. An empty paragraph section is the footer alone.
// AvatarURL is set only for an https github avatar, and only when image is true.
// Placeholder is true only when image is true and the src is the embedded PNG.
func renderCard(src, paragraphs string, image bool) transport.Message {
	prefix := ""
	if image {
		prefix = imgTag(src)
	}
	reserve := utf8.RuneCountInString(prefix) + utf8.RuneCountInString(footerTag)
	budget := MaxTextRunes - reserve
	if budget < 0 {
		budget = 0
	}
	msg := transport.Message{HTML: prefix + capRunes(paragraphs, budget) + footerTag}
	if !image {
		return msg
	}
	if src == placeholderSrc {
		msg.Placeholder = true
		return msg
	}
	msg.AvatarURL = src
	return msg
}

func imgTag(src string) string {
	return `<img src="` + html.EscapeString(src) + `"/>`
}

// avatarSrc returns sender.avatar_url, or the placeholder src.
// The URL is kept only when it parses, the scheme is https, and the host is avatars.githubusercontent.com.
func avatarSrc(raw string) string {
	raw = oneLine(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != avatarHost {
		return placeholderSrc
	}
	return raw
}

func writePush(b *strings.Builder, p payload, kind, name string) {
	if p.Repository.FullName != "" {
		fmt.Fprintf(b, "<p><b>Repository:</b> %s</p>", esc(p.Repository.FullName))
	}
	label := "Branch"
	if kind == "tag" {
		label = "Tag"
	}
	fmt.Fprintf(b, "<p><b>%s:</b> %s</p>", label, esc(name))
	if who := pusherName(p); who != "" {
		fmt.Fprintf(b, "<p><b>Pusher:</b> %s</p>", esc(who))
	}
	if u := commitURL(p.HeadCommit.URL); u != "" {
		eu := esc(u)
		fmt.Fprintf(b, `<p><b>Commit:</b> <a href="%s">%s</a></p>`, eu, eu)
	}
}

func writeOther(b *strings.Builder, event string, p payload) {
	if p.Repository.FullName != "" {
		fmt.Fprintf(b, "<p><b>Repository:</b> %s</p>", esc(p.Repository.FullName))
	}
	if p.Sender.Login != "" {
		fmt.Fprintf(b, "<p><b>Sender:</b> %s</p>", esc(p.Sender.Login))
	}
	fmt.Fprintf(b, "<p><b>Event:</b> %s</p>", esc(event))
	if p.Action != "" {
		fmt.Fprintf(b, "<p><b>Action:</b> %s</p>", esc(p.Action))
	}
}

func pusherName(p payload) string {
	if p.Sender.Login != "" {
		return p.Sender.Login
	}
	if p.Pusher.Name != "" {
		return p.Pusher.Name
	}
	return p.HeadCommit.Author.Username
}

func commitURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" {
		return ""
	}
	return raw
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

func esc(s string) string {
	return html.EscapeString(oneLine(s))
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

func capRunes(s string, n int) string {
	if n < 0 {
		n = 0
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	out := make([]rune, 0, n)
	for _, r := range s {
		if len(out) == n {
			break
		}
		out = append(out, r)
	}
	return string(out)
}
