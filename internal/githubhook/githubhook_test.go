package githubhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestValidSignature(t *testing.T) {
	const secret = "test-secret"
	body := []byte(`{"zen":"keep","repository":{"full_name":"octo/hello"}}`)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	good := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	if !ValidSignature(secret, good, body) {
		t.Fatal("valid signature rejected")
	}
	if ValidSignature(secret, good, []byte(`{"zen":"other"}`)) {
		t.Fatal("signature accepted for a different body")
	}
	if ValidSignature(secret, "sha256="+strings.Repeat("00", sha256.Size), body) {
		t.Fatal("zero mac accepted")
	}
	if ValidSignature(secret, "", body) || ValidSignature(secret, "sha1=abcd", body) {
		t.Fatal("missing or non-sha256 header accepted")
	}
	if ValidSignature("other-secret", good, body) {
		t.Fatal("wrong secret accepted")
	}
}

func TestPushMessage(t *testing.T) {
	push := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"octo/hello","html_url":"https://example.invalid/raw-only"},"pusher":{"name":"pusher-name"},"sender":{"login":"sender-login"},"head_commit":{"url":"https://github.com/octo/hello/commit/abc","message":"subject line\nbody line","id":"deadbeefraw","author":{"username":"author-name"}}}`)
	got := Message("push", push, true)
	want := strings.Join([]string{
		`<img src="tg://photo?id=placeholder"/>`,
		`<p><b>Repository:</b> octo/hello</p>`,
		`<p><b>Branch:</b> main</p>`,
		`<p><b>Pusher:</b> sender-login</p>`,
		`<p><b>Commit:</b> <a href="https://github.com/octo/hello/commit/abc">https://github.com/octo/hello/commit/abc</a></p>`,
		`<footer>Sent via sakamoto-bot</footer>`,
	}, "")
	if got.HTML != want {
		t.Fatalf("push html\n%s", got.HTML)
	}
	if got.AvatarURL != "" || !got.Placeholder || !strings.HasSuffix(got.HTML, "<footer>Sent via sakamoto-bot</footer>") {
		t.Fatalf("push tail avatar %q placeholder %v html %q", got.AvatarURL, got.Placeholder, got.HTML)
	}
	for _, banned := range []string{"body line", "deadbeefraw", "raw-only", "pusher-name", "subject line"} {
		if strings.Contains(got.HTML, banned) {
			t.Fatalf("push text leaked %q in %q", banned, got.HTML)
		}
	}

	tag := []byte(`{"ref":"refs/tags/release/1.2","repository":{"full_name":"octo/hello"},"pusher":{"name":"pat"}}`)
	got = Message("push", tag, true)
	if !strings.Contains(got.HTML, "<p><b>Tag:</b> release/1.2</p>") || !strings.Contains(got.HTML, "<p><b>Pusher:</b> pat</p>") {
		t.Fatalf("tag html %q", got.HTML)
	}
	if strings.Contains(got.HTML, "<b>Branch:</b>") || strings.Contains(got.HTML, "<b>Commit:</b>") {
		t.Fatalf("tag html has branch or commit %q", got.HTML)
	}

	off := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"octo/hello"},"sender":{"login":"octo"},"head_commit":{"url":"https://example.invalid/commit/abc"}}`)
	got = Message("push", off, true)
	if strings.Contains(got.HTML, "Commit") || strings.Contains(got.HTML, "example.invalid") {
		t.Fatalf("non-github commit kept %q", got.HTML)
	}
	httpURL := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"octo/hello"},"head_commit":{"url":"http://github.com/octo/hello/commit/abc"}}`)
	got = Message("push", httpURL, true)
	if strings.Contains(got.HTML, "Commit") {
		t.Fatalf("http commit kept %q", got.HTML)
	}
}

func TestPushWithoutRef(t *testing.T) {
	body := []byte(`{"ref":"refs/notes/x","repository":{"full_name":"octo/hello"},"sender":{"login":"octo"}}`)
	got := Message("push", body, true)
	want := strings.Join([]string{
		`<img src="tg://photo?id=placeholder"/>`,
		`<p><b>Repository:</b> octo/hello</p>`,
		`<p><b>Sender:</b> octo</p>`,
		`<p><b>Event:</b> push</p>`,
		`<footer>Sent via sakamoto-bot</footer>`,
	}, "")
	if got.HTML != want {
		t.Fatalf("html %q", got.HTML)
	}
	if got.AvatarURL != "" || !strings.HasSuffix(got.HTML, "<footer>Sent via sakamoto-bot</footer>") {
		t.Fatalf("tail avatar %q html %q", got.AvatarURL, got.HTML)
	}
}

func TestOtherEventMessage(t *testing.T) {
	body := []byte(`{"action":"opened","repository":{"full_name":"octo/hello"},"sender":{"login":"octo"},"zen":"keep-calm"}`)
	got := Message("issues", body, true)
	want := strings.Join([]string{
		`<img src="tg://photo?id=placeholder"/>`,
		`<p><b>Repository:</b> octo/hello</p>`,
		`<p><b>Sender:</b> octo</p>`,
		`<p><b>Event:</b> issues</p>`,
		`<p><b>Action:</b> opened</p>`,
		`<footer>Sent via sakamoto-bot</footer>`,
	}, "")
	if got.HTML != want {
		t.Fatalf("html %q", got.HTML)
	}
	if got.AvatarURL != "" || !strings.HasSuffix(got.HTML, "<footer>Sent via sakamoto-bot</footer>") {
		t.Fatalf("tail avatar %q html %q", got.AvatarURL, got.HTML)
	}
	if strings.Contains(got.HTML, "keep-calm") {
		t.Fatalf("zen leaked %q", got.HTML)
	}
}

func TestHTMLEscapes(t *testing.T) {
	body := []byte(`{"repository":{"full_name":"a<b>&c"},"sender":{"login":"x<y"}}`)
	got := Message("issues", body, true)
	if !strings.Contains(got.HTML, "a&lt;b&gt;&amp;c") || !strings.Contains(got.HTML, "x&lt;y") {
		t.Fatalf("html %q", got.HTML)
	}
	if strings.Contains(got.HTML, "a<b>") {
		t.Fatalf("raw < in %q", got.HTML)
	}
}

func TestPushAvatarURL(t *testing.T) {
	const avatar = "https://avatars.githubusercontent.com/in/1?v=4"
	body := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"octo/hello"},"sender":{"login":"octo","avatar_url":"` + avatar + `"},"head_commit":{"url":"https://github.com/octo/hello/commit/abc"}}`)
	got := Message("push", body, true)
	if got.AvatarURL != avatar || got.Placeholder {
		t.Fatalf("avatar %q placeholder %v", got.AvatarURL, got.Placeholder)
	}
	if !strings.Contains(got.HTML, `<img src="`+avatar+`"/>`) {
		t.Fatalf("img %q", got.HTML)
	}
	if strings.Contains(got.HTML, placeholderSrc) {
		t.Fatalf("placeholder kept %q", got.HTML)
	}
}

func TestMessageHasNoPhotoURL(t *testing.T) {
	const accepted = "https://avatars.githubusercontent.com/u/1?v=4"
	const userinfo = "https://user:pass@avatars.githubusercontent.com/u/1"
	cases := []struct {
		event  string
		body   string
		avatar string
	}{
		{event: "push", body: `{"head_commit":{"author":{"username":"octo"}},"sender":{"avatar_url":"https://evil.example/a.png"}}`},
		{event: "push", body: `{"head_commit":{"author":{"username":"dependabot[bot]"}}}`},
		{event: "issues", body: `{"sender":{"avatar_url":"` + accepted + `"}}`, avatar: accepted},
		{event: "issues", body: `{"sender":{"avatar_url":"` + userinfo + `"}}`, avatar: userinfo},
		{event: "issues", body: `{"sender":{"avatar_url":"http://avatars.githubusercontent.com/u/1"}}`},
		{event: "issues", body: `{"sender":{"avatar_url":"https://avatars.githubusercontent.com.evil.example/u/1"}}`},
	}
	for _, tc := range cases {
		got := Message(tc.event, []byte(tc.body), true)
		if got.AvatarURL != tc.avatar {
			t.Fatalf("avatar %q for %s", got.AvatarURL, tc.body)
		}
		img := `<img src="tg://photo?id=placeholder"/>`
		if tc.avatar != "" {
			img = `<img src="` + tc.avatar + `"/>`
		}
		if !strings.Contains(got.HTML, img) {
			t.Fatalf("img %q for %s", got.HTML, tc.body)
		}
		if !strings.HasSuffix(got.HTML, "<footer>Sent via sakamoto-bot</footer>") {
			t.Fatalf("footer %q", got.HTML)
		}
	}
}

func TestMessageHasNoEmoji(t *testing.T) {
	samples := []struct {
		event string
		body  string
	}{
		{event: "push", body: `{"ref":"refs/heads/main","repository":{"full_name":"octo/hello"},"sender":{"login":"octo","avatar_url":"https://avatars.githubusercontent.com/in/1?v=4"},"head_commit":{"url":"https://github.com/octo/hello/commit/abc"}}`},
		{event: "push", body: `{"ref":"refs/tags/v1","repository":{"full_name":"octo/hello"},"pusher":{"name":"pat"}}`},
		{event: "issues", body: `{"action":"opened","repository":{"full_name":"octo/hello"},"sender":{"login":"octo"}}`},
		{event: "push", body: `{"ref":"refs/notes/x","repository":{"full_name":"octo/hello"},"sender":{"login":"octo"}}`},
	}
	const banned = "📦🌿👤💬"
	for _, tc := range samples {
		got := Message(tc.event, []byte(tc.body), true)
		for _, r := range got.HTML {
			if strings.ContainsRune(banned, r) || r > 0xFFFF || (r >= 0x2190 && r <= 0x2BFF) {
				t.Fatalf("emoji %U in %s %q", r, tc.event, got.HTML)
			}
		}
	}
}

func TestFooterText(t *testing.T) {
	const want = "<footer>Sent via sakamoto-bot</footer>"
	samples := []struct {
		event string
		body  string
	}{
		{event: "push", body: `{"ref":"refs/heads/main","repository":{"full_name":"octo/hello"},"sender":{"avatar_url":"https://avatars.githubusercontent.com/in/1?v=4"}}`},
		{event: "issues", body: `{"action":"opened","sender":{"login":"octo"}}`},
		{event: "push", body: `{}`},
	}
	for _, tc := range samples {
		got := Message(tc.event, []byte(tc.body), true)
		if !strings.Contains(got.HTML, want) || !strings.HasSuffix(got.HTML, want) {
			t.Fatalf("footer %q", got.HTML)
		}
	}
}

func TestEmptyCardIsFooterOnly(t *testing.T) {
	got := renderCard(placeholderSrc, "", true)
	want := `<img src="tg://photo?id=placeholder"/><footer>Sent via sakamoto-bot</footer>`
	if got.HTML != want || got.AvatarURL != "" || !got.Placeholder {
		t.Fatalf("empty html %q avatar %q placeholder %v", got.HTML, got.AvatarURL, got.Placeholder)
	}
}

func TestEmptyCardWithoutImageIsFooter(t *testing.T) {
	got := renderCard("https://avatars.githubusercontent.com/u/1", "", false)
	if got.HTML != footerTag || got.AvatarURL != "" || got.Placeholder || strings.Contains(got.HTML, "<img") {
		t.Fatalf("empty html %q avatar %q placeholder %v", got.HTML, got.AvatarURL, got.Placeholder)
	}
}

func TestMessageWithoutImage(t *testing.T) {
	push := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"octo/hello"},"sender":{"login":"octo"},"head_commit":{"url":"https://github.com/octo/hello/commit/abc"}}`)
	got := Message("push", push, false)
	if !strings.Contains(got.HTML, "<p><b>Repository:</b> octo/hello</p>") || !strings.Contains(got.HTML, "<footer>Sent via sakamoto-bot</footer>") {
		t.Fatalf("html %q", got.HTML)
	}
	if strings.Contains(got.HTML, "<img") || got.AvatarURL != "" || got.Placeholder {
		t.Fatalf("image html %q avatar %q placeholder %v", got.HTML, got.AvatarURL, got.Placeholder)
	}
	if !strings.HasPrefix(got.HTML, "<p>") {
		t.Fatalf("order %q", got.HTML)
	}

	const avatar = "https://avatars.githubusercontent.com/u/1?v=4"
	withAvatar := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"octo/hello"},"sender":{"login":"octo","avatar_url":"` + avatar + `"}}`)
	got = Message("push", withAvatar, false)
	if strings.Contains(got.HTML, "<img") || strings.Contains(got.HTML, avatar) || got.AvatarURL != "" || got.Placeholder {
		t.Fatalf("avatar html %q avatar %q placeholder %v", got.HTML, got.AvatarURL, got.Placeholder)
	}
}

func TestCapRunesWithoutImage(t *testing.T) {
	huge := strings.Repeat("я", 5000)
	got := Message("push", []byte(`{"repository":{"full_name":"`+huge+`"}}`), false)
	if !utf8.ValidString(got.HTML) || utf8.RuneCountInString(got.HTML) != MaxTextRunes {
		t.Fatalf("cap runes=%d valid=%v", utf8.RuneCountInString(got.HTML), utf8.ValidString(got.HTML))
	}
	const prefix = `<p><b>Repository:</b> `
	if !strings.HasPrefix(got.HTML, prefix) || strings.Contains(got.HTML, "<img") {
		t.Fatalf("cap prefix %q", got.HTML)
	}
	if got.AvatarURL != "" || got.Placeholder || !strings.HasSuffix(got.HTML, footerTag) {
		t.Fatalf("cap tail avatar %q placeholder %v", got.AvatarURL, got.Placeholder)
	}
}

func TestCapRunes(t *testing.T) {
	huge := strings.Repeat("я", 5000)
	got := Message("push", []byte(`{"repository":{"full_name":"`+huge+`"}}`), true)
	if !utf8.ValidString(got.HTML) || utf8.RuneCountInString(got.HTML) != MaxTextRunes {
		t.Fatalf("cap runes=%d valid=%v", utf8.RuneCountInString(got.HTML), utf8.ValidString(got.HTML))
	}
	const prefix = `<img src="tg://photo?id=placeholder"/><p><b>Repository:</b> `
	if !strings.HasPrefix(got.HTML, prefix) {
		t.Fatalf("cap dropped the repository line: %q", got.HTML[:len(prefix)])
	}
	if got.AvatarURL != "" || !strings.HasSuffix(got.HTML, "<footer>Sent via sakamoto-bot</footer>") {
		end := got.HTML
		if len(end) > 80 {
			end = end[len(end)-80:]
		}
		t.Fatalf("cap tail avatar %q html end %q", got.AvatarURL, end)
	}
}

func TestDedupRemembersLast1024(t *testing.T) {
	var d Dedup
	if d.Has("") {
		t.Fatal("empty id is present")
	}
	d.Add("")
	if d.Has("") {
		t.Fatal("empty id was stored")
	}
	for i := 0; i < 1024; i++ {
		id := fmt.Sprintf("d-%d", i)
		if d.Has(id) {
			t.Fatalf("present before add %s", id)
		}
		d.Add(id)
	}
	if !d.Has("d-0") || !d.Has("d-1023") {
		t.Fatal("id inside the window was dropped")
	}
	d.Add("d-1")
	if !d.Has("d-0") {
		t.Fatal("re-adding an id evicted the oldest")
	}
	d.Add("d-1024")
	if d.Has("d-0") {
		t.Fatal("oldest id was kept past 1024")
	}
	if !d.Has("d-1") || !d.Has("d-1024") {
		t.Fatal("window after eviction is wrong")
	}
	if maxDeliveries != 1024 {
		t.Fatalf("maxDeliveries = %d, want 1024", maxDeliveries)
	}
}
