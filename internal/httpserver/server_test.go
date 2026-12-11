package httpserver

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"service/internal/config"
	"service/internal/notifyconfig"
)

const (
	testToken  = "1:test-token"
	testChat   = "chat-1"
	testSecret = "test-secret"
)

type capture struct {
	mu       sync.Mutex
	calls    int
	texts    []string
	uris     []string
	failNext int
	allow    map[string]struct{}
}

func (c *capture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.uris = append(c.uris, r.RequestURI)
	fail := c.failNext > 0
	if fail {
		c.failNext--
	}
	chatID, text, err := readRich(r)
	if err != nil {
		http.Error(w, "bad", http.StatusBadRequest)
		return
	}
	if !c.allows(chatID) {
		http.Error(w, "chat", http.StatusBadRequest)
		return
	}
	c.texts = append(c.texts, text)
	if fail {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"ok":false}`)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"ok":true}`)
}

func readRich(r *http.Request) (chatID, html string, err error) {
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		if err = r.ParseMultipartForm(1 << 20); err != nil {
			return "", "", err
		}
		var rich struct {
			HTML string `json:"html"`
		}
		if err = json.Unmarshal([]byte(r.FormValue("rich_message")), &rich); err != nil {
			return "", "", err
		}
		return r.FormValue("chat_id"), rich.HTML, nil
	}
	var body struct {
		ChatID string `json:"chat_id"`
		Rich   struct {
			HTML string `json:"html"`
		} `json:"rich_message"`
	}
	if err = json.NewDecoder(r.Body).Decode(&body); err != nil {
		return "", "", err
	}
	return body.ChatID, body.Rich.HTML, nil
}

func (c *capture) allows(id string) bool {
	if len(c.allow) == 0 {
		return id == testChat
	}
	_, ok := c.allow[id]
	return ok
}

func (c *capture) Calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func (c *capture) Texts() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.texts))
	copy(out, c.texts)
	return out
}

func (c *capture) URIs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.uris))
	copy(out, c.uris)
	return out
}

func testNotify() notifyconfig.Config {
	return notifyconfig.Config{
		Bots: map[string]notifyconfig.Bot{
			"alpha": {ID: "alpha", Transport: "telegram", TokenEnv: "TELEGRAM_BOT_TOKEN"},
		},
		Channels: map[string]notifyconfig.Channel{
			"devs": {ID: "devs", Bot: "alpha", ChatID: testChat},
		},
		Routes: []notifyconfig.Route{{
			Events:      []string{"push", "ping"},
			RefsOmitted: true,
			Channel:     "devs",
		}},
	}
}

func testConfig(base string) config.Config {
	return config.Config{
		GitHubWebhookSecret: testSecret,
		ListenAddr:          ":8080",
		TelegramAPIBase:     base,
		Notify:              testNotify(),
		Tokens:              map[string]string{"TELEGRAM_BOT_TOKEN": testToken},
	}
}

func newHandler(base string) http.Handler {
	return Handler(testConfig(base), slog.New(slog.DiscardHandler))
}

func sign(body []byte) string {
	mac := hmac.New(sha256.New, []byte(testSecret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func postHook(h http.Handler, event, delivery, sig string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/hooks/github", bytes.NewReader(body))
	if event != "" {
		req.Header.Set("X-GitHub-Event", event)
	}
	if delivery != "" {
		req.Header.Set("X-GitHub-Delivery", delivery)
	}
	if sig != "" {
		req.Header.Set("X-Hub-Signature-256", sig)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthz(t *testing.T) {
	h := newHandler("http://127.0.0.1:1")
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("healthz %d %q", rec.Code, rec.Body.String())
	}
}

func TestValidSignatureSendsOnce(t *testing.T) {
	cap := &capture{}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	h := newHandler(tg.URL)
	body := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"octo/hello"},"sender":{"login":"octo"},"head_commit":{"message":"subject line\nrest"}}`)
	rec := postHook(h, "push", "deliv-1", sign(body), body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if cap.Calls() != 1 {
		t.Fatalf("calls %d", cap.Calls())
	}
	uris := cap.URIs()
	if len(uris) != 1 || uris[0] != "/bot"+testToken+"/sendRichMessage" || strings.Contains(uris[0], "%3A") {
		t.Fatalf("uri %q", uris)
	}
}

func TestBadSignature401(t *testing.T) {
	body := []byte(`{"repository":{"full_name":"octo/hello"}}`)
	cases := []struct {
		name string
		sig  string
	}{
		{name: "wrong", sig: "sha256=" + strings.Repeat("00", sha256.Size)},
		{name: "missing", sig: ""},
		{name: "prefix", sig: "sha256="},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cap := &capture{}
			tg := httptest.NewServer(cap)
			t.Cleanup(tg.Close)
			h := newHandler(tg.URL)
			rec := postHook(h, "push", "deliv-bad", tc.sig, body)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status %d", rec.Code)
			}
			if cap.Calls() != 0 {
				t.Fatalf("calls %d", cap.Calls())
			}
			// The rejected id is not recorded: a later valid delivery still sends.
			again := postHook(h, "push", "deliv-bad", sign(body), body)
			if again.Code != http.StatusOK || cap.Calls() != 1 {
				t.Fatalf("retry status %d calls %d", again.Code, cap.Calls())
			}
		})
	}
}

func TestRepeatDeliveryDoesNotSendTwice(t *testing.T) {
	cap := &capture{}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	h := newHandler(tg.URL)
	body := []byte(`{"repository":{"full_name":"octo/hello"},"sender":{"login":"octo"}}`)
	sig := sign(body)
	first := postHook(h, "push", "deliv-repeat", sig, body)
	second := postHook(h, "push", "deliv-repeat", sig, body)
	if first.Code != http.StatusOK || second.Code != http.StatusOK {
		t.Fatalf("status %d %d", first.Code, second.Code)
	}
	if cap.Calls() != 1 {
		t.Fatalf("calls %d", cap.Calls())
	}
}

func TestNoMatchRecordsAndDoesNotSend(t *testing.T) {
	cap := &capture{}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	h := newHandler(tg.URL)
	// issues is not on the route. A push for any repository matches.
	miss := []byte(`{"repository":{"full_name":"octo/hello"}}`)
	first := postHook(h, "issues", "deliv-miss", sign(miss), miss)
	if first.Code != http.StatusOK {
		t.Fatalf("status %d", first.Code)
	}
	if cap.Calls() != 0 {
		t.Fatalf("calls %d", cap.Calls())
	}
	// The id was recorded, so a later matching payload with the same id does not send.
	hit := []byte(`{"repository":{"full_name":"octo/hello"}}`)
	second := postHook(h, "push", "deliv-miss", sign(hit), hit)
	if second.Code != http.StatusOK || cap.Calls() != 0 {
		t.Fatalf("second status %d calls %d", second.Code, cap.Calls())
	}
}

func TestPingAndPushText(t *testing.T) {
	cap := &capture{}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	h := newHandler(tg.URL)

	push := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"octo/hello","html_url":"https://example.invalid/raw-only"},"sender":{"login":"octo"},"head_commit":{"message":"subject line\nbody line","id":"deadbeefraw"}}`)
	rec := postHook(h, "push", "deliv-push", sign(push), push)
	if rec.Code != http.StatusOK {
		t.Fatalf("push status %d", rec.Code)
	}

	ping := []byte(`{"zen":"keep-calm","repository":{"full_name":"octo/hello"},"sender":{"login":"octo"}}`)
	rec = postHook(h, "ping", "deliv-ping", sign(ping), ping)
	if rec.Code != http.StatusOK {
		t.Fatalf("ping status %d", rec.Code)
	}

	texts := cap.Texts()
	if len(texts) != 2 {
		t.Fatalf("texts %d", len(texts))
	}
	if !strings.Contains(texts[0], "<p><b>Repository:</b> octo/hello</p>") || !strings.Contains(texts[0], "<p><b>Branch:</b> main</p>") {
		t.Fatalf("push text %q", texts[0])
	}
	if strings.Contains(texts[0], "deadbeefraw") || strings.Contains(texts[0], "raw-only") || strings.Contains(texts[0], "body line") {
		t.Fatalf("push text pasted json %q", texts[0])
	}
	if !strings.Contains(texts[1], "<p><b>Event:</b> ping</p>") || !strings.Contains(texts[1], "octo/hello") {
		t.Fatalf("ping text %q", texts[1])
	}
	if strings.Contains(texts[1], "keep-calm") {
		t.Fatalf("ping text pasted zen %q", texts[1])
	}
}

func TestTelegramFailureIs502(t *testing.T) {
	cap := &capture{failNext: 1}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	h := newHandler(tg.URL)
	body := []byte(`{"repository":{"full_name":"octo/hello"}}`)
	sig := sign(body)
	first := postHook(h, "push", "deliv-retry", sig, body)
	if first.Code != http.StatusBadGateway {
		t.Fatalf("first status %d", first.Code)
	}
	second := postHook(h, "push", "deliv-retry", sig, body)
	if second.Code != http.StatusOK {
		t.Fatalf("second status %d", second.Code)
	}
	if cap.Calls() != 2 {
		t.Fatalf("calls %d", cap.Calls())
	}
}

func TestTwoChannelsSend(t *testing.T) {
	cap := &capture{allow: map[string]struct{}{"chat-1": {}, "chat-2": {}}}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	cfg := testConfig(tg.URL)
	cfg.Notify.Channels["ops"] = notifyconfig.Channel{ID: "ops", Bot: "alpha", ChatID: "chat-2"}
	cfg.Notify.Routes = append(cfg.Notify.Routes, notifyconfig.Route{
		Events:      []string{"push"},
		RefsOmitted: true,
		Channel:     "ops",
	})
	h := Handler(cfg, slog.New(slog.DiscardHandler))
	body := []byte(`{"repository":{"full_name":"octo/hello"},"ref":"refs/tags/v1"}`)
	rec := postHook(h, "push", "deliv-two", sign(body), body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if cap.Calls() != 2 {
		t.Fatalf("calls %d", cap.Calls())
	}
	uris := cap.URIs()
	if len(uris) != 2 {
		t.Fatalf("uris %v", uris)
	}
	for _, u := range uris {
		if !strings.HasSuffix(u, "/sendRichMessage") {
			t.Fatalf("uri %s", u)
		}
	}
}

func TestPartialSendFailureDoesNotRecord(t *testing.T) {
	cap := &capture{failNext: 1, allow: map[string]struct{}{"chat-1": {}, "chat-2": {}}}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	cfg := testConfig(tg.URL)
	cfg.Notify.Channels["ops"] = notifyconfig.Channel{ID: "ops", Bot: "alpha", ChatID: "chat-2"}
	cfg.Notify.Routes = append(cfg.Notify.Routes, notifyconfig.Route{
		Events:      []string{"push"},
		RefsOmitted: true,
		Channel:     "ops",
	})
	h := Handler(cfg, slog.New(slog.DiscardHandler))
	body := []byte(`{"repository":{"full_name":"octo/hello"}}`)
	sig := sign(body)
	first := postHook(h, "push", "deliv-part", sig, body)
	if first.Code != http.StatusBadGateway || cap.Calls() != 2 {
		t.Fatalf("first status %d calls %d", first.Code, cap.Calls())
	}
	second := postHook(h, "push", "deliv-part", sig, body)
	if second.Code != http.StatusOK || cap.Calls() != 4 {
		t.Fatalf("second status %d calls %d", second.Code, cap.Calls())
	}
}

func TestBodyOverMiBIs413(t *testing.T) {
	cap := &capture{}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	h := newHandler(tg.URL)
	body := bytes.Repeat([]byte("a"), (1<<20)+1)
	rec := postHook(h, "push", "deliv-big", sign(body), body)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d", rec.Code)
	}
	if cap.Calls() != 0 {
		t.Fatalf("calls %d", cap.Calls())
	}
	small := []byte(`{"repository":{"full_name":"octo/hello"}}`)
	again := postHook(h, "push", "deliv-big", sign(small), small)
	if again.Code != http.StatusOK || cap.Calls() != 1 {
		t.Fatalf("retry status %d calls %d", again.Code, cap.Calls())
	}
}

type deliveryLog struct {
	Level    string  `json:"level"`
	Msg      string  `json:"msg"`
	Event    string  `json:"event"`
	Repo     string  `json:"repo"`
	Ref      string  `json:"ref"`
	Delivery string  `json:"delivery"`
	Outcome  string  `json:"outcome"`
	Channels *string `json:"channels"`
}

func decodeLogs(t *testing.T, text string) []deliveryLog {
	t.Helper()
	var out []deliveryLog
	for _, line := range strings.Split(text, "\n") {
		if line == "" {
			continue
		}
		var got deliveryLog
		if err := json.Unmarshal([]byte(line), &got); err != nil {
			t.Fatalf("log json: %v %s", err, line)
		}
		out = append(out, got)
	}
	return out
}

func assertDelivery(t *testing.T, got deliveryLog, level, event, repo, ref, delivery, outcome, channels string) {
	t.Helper()
	if got.Msg != "delivery" || got.Level != level || got.Event != event || got.Repo != repo || got.Ref != ref || got.Delivery != delivery || got.Outcome != outcome {
		t.Fatalf("log %+v", got)
	}
	if outcome == "sent" {
		if got.Channels == nil || *got.Channels != channels {
			t.Fatalf("channels %+v", got)
		}
		return
	}
	if got.Channels != nil {
		t.Fatalf("channels set for %s: %q", outcome, *got.Channels)
	}
}

func TestDeliveryOutcomesLogged(t *testing.T) {
	cap := &capture{}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	var buf bytes.Buffer
	h := Handler(testConfig(tg.URL), slog.New(slog.NewJSONHandler(&buf, nil)))

	body := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"octo/hello"}}`)
	sig := sign(body)
	first := postHook(h, "push", "deliv-log", sig, body)
	second := postHook(h, "push", "deliv-log", sig, body)
	if first.Code != http.StatusOK || second.Code != http.StatusOK {
		t.Fatalf("status %d %d", first.Code, second.Code)
	}
	if cap.Calls() != 1 {
		t.Fatalf("calls %d", cap.Calls())
	}

	miss := []byte(`{"repository":{"full_name":"other/repo"},"ref":"refs/heads/dev"}`)
	rec := postHook(h, "issues", "deliv-none", sign(miss), miss)
	if rec.Code != http.StatusOK || cap.Calls() != 1 {
		t.Fatalf("miss status %d calls %d", rec.Code, cap.Calls())
	}

	text := buf.String()
	if strings.Contains(text, testChat) {
		t.Fatalf("log contains chat id %q", text)
	}
	lines := decodeLogs(t, text)
	if len(lines) != 3 {
		t.Fatalf("lines %d %s", len(lines), text)
	}
	assertDelivery(t, lines[0], "INFO", "push", "octo/hello", "refs/heads/main", "deliv-log", "sent", "devs")
	assertDelivery(t, lines[1], "INFO", "push", "octo/hello", "refs/heads/main", "deliv-log", "duplicate", "")
	assertDelivery(t, lines[2], "INFO", "issues", "other/repo", "refs/heads/dev", "deliv-none", "no_match", "")
}

func TestSentLogJoinsChannelsInOrder(t *testing.T) {
	cap := &capture{allow: map[string]struct{}{"chat-1": {}, "chat-2": {}}}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	cfg := testConfig(tg.URL)
	cfg.Notify.Channels["ops"] = notifyconfig.Channel{ID: "ops", Bot: "alpha", ChatID: "chat-2"}
	cfg.Notify.Routes = append(cfg.Notify.Routes, notifyconfig.Route{
		Events:      []string{"push"},
		RefsOmitted: true,
		Channel:     "ops",
	})
	var buf bytes.Buffer
	h := Handler(cfg, slog.New(slog.NewJSONHandler(&buf, nil)))
	body := []byte(`{"repository":{"full_name":"octo/hello"},"ref":"refs/tags/v1"}`)
	rec := postHook(h, "push", "deliv-chans", sign(body), body)
	if rec.Code != http.StatusOK || cap.Calls() != 2 {
		t.Fatalf("status %d calls %d", rec.Code, cap.Calls())
	}
	text := buf.String()
	if strings.Contains(text, "chat-1") || strings.Contains(text, "chat-2") {
		t.Fatalf("log contains chat id %q", text)
	}
	lines := decodeLogs(t, text)
	if len(lines) != 1 {
		t.Fatalf("lines %d %s", len(lines), text)
	}
	assertDelivery(t, lines[0], "INFO", "push", "octo/hello", "refs/tags/v1", "deliv-chans", "sent", "devs,ops")
}

func TestSendFailedLogOmitsError(t *testing.T) {
	cap := &capture{failNext: 1}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	var buf bytes.Buffer
	h := Handler(testConfig(tg.URL), slog.New(slog.NewJSONHandler(&buf, nil)))
	body := []byte(`{"repository":{"full_name":"octo/hello"},"ref":"refs/heads/main"}`)
	sig := sign(body)
	first := postHook(h, "push", "deliv-fail", sig, body)
	if first.Code != http.StatusBadGateway {
		t.Fatalf("status %d", first.Code)
	}
	text := buf.String()
	if strings.Contains(text, testChat) || strings.Contains(text, testToken) || strings.Contains(text, `"err"`) {
		t.Fatalf("log leaked %q", text)
	}
	lines := decodeLogs(t, text)
	if len(lines) != 1 {
		t.Fatalf("lines %d %s", len(lines), text)
	}
	assertDelivery(t, lines[0], "ERROR", "push", "octo/hello", "refs/heads/main", "deliv-fail", "send_failed", "")

	second := postHook(h, "push", "deliv-fail", sig, body)
	if second.Code != http.StatusOK || cap.Calls() != 2 {
		t.Fatalf("retry status %d calls %d", second.Code, cap.Calls())
	}
}

func TestBadBodyLogsEmptyFacts(t *testing.T) {
	cap := &capture{}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)
	var buf bytes.Buffer
	h := Handler(testConfig(tg.URL), slog.New(slog.NewJSONHandler(&buf, nil)))
	body := []byte(`not-json`)
	rec := postHook(h, "push", "deliv-bad-json", sign(body), body)
	if rec.Code != http.StatusOK || cap.Calls() != 0 {
		t.Fatalf("status %d calls %d", rec.Code, cap.Calls())
	}
	text := buf.String()
	if strings.Contains(text, testChat) {
		t.Fatalf("log contains chat id %q", text)
	}
	lines := decodeLogs(t, text)
	if len(lines) != 1 {
		t.Fatalf("lines %d %s", len(lines), text)
	}
	assertDelivery(t, lines[0], "INFO", "push", "", "", "deliv-bad-json", "no_match", "")
}

func TestRouteImage(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"octo/hello"},"sender":{"login":"octo"}}`)
	cap := &capture{}
	tg := httptest.NewServer(cap)
	t.Cleanup(tg.Close)

	h := newHandler(tg.URL)
	rec := postHook(h, "push", "deliv-no-image", sign(body), body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	texts := cap.Texts()
	if len(texts) != 1 || strings.Contains(texts[0], "<img") {
		t.Fatalf("default html %q", texts)
	}

	cfg := testConfig(tg.URL)
	cfg.Notify.Routes[0].Image = true
	h = Handler(cfg, slog.New(slog.DiscardHandler))
	rec = postHook(h, "push", "deliv-image", sign(body), body)
	if rec.Code != http.StatusOK {
		t.Fatalf("image status %d", rec.Code)
	}
	texts = cap.Texts()
	if len(texts) != 2 || !strings.Contains(texts[1], "<img") {
		t.Fatalf("image html %q", texts)
	}
}
