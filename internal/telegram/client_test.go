package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"service/internal/transport"
)

func TestSendMessageHTML(t *testing.T) {
	const html = `<img src="tg://photo?id=placeholder"/><b>Hi</b>`
	var mu sync.Mutex
	var got struct {
		path, ctype string
		raw         []byte
		gets        int
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method != http.MethodPost {
			got.gets++
			t.Errorf("method %s", r.Method)
			return
		}
		got.path = r.URL.Path
		got.ctype = r.Header.Get("Content-Type")
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read: %v", err)
			return
		}
		got.raw = raw
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL, "1:test", "-100")
	if err := c.Send(context.Background(), transport.Message{HTML: html, Placeholder: true}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got.gets != 0 || !strings.HasSuffix(got.path, "/sendRichMessage") {
		t.Fatalf("gets %d path %s", got.gets, got.path)
	}
	if strings.Contains(got.path, "/sendPhoto") || strings.HasSuffix(got.path, "/sendMessage") {
		t.Fatalf("path %s", got.path)
	}
	if !strings.HasPrefix(got.ctype, "multipart/form-data") {
		t.Fatalf("content-type %s", got.ctype)
	}
	if !bytes.Contains(got.raw, []byte("tg://photo?id=placeholder")) || !bytes.Contains(got.raw, placeholderPNG) {
		t.Fatalf("body missing placeholder or png (%d bytes)", len(got.raw))
	}
	if !bytes.Contains(got.raw, []byte(`attach://placeholder`)) || !bytes.Contains(got.raw, []byte(`name="placeholder"`)) {
		t.Fatalf("body missing media attach")
	}
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(got.raw))
	req.Header.Set("Content-Type", got.ctype)
	if err := req.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	if req.FormValue("chat_id") != "-100" {
		t.Fatalf("chat %q", req.FormValue("chat_id"))
	}
	var rich struct {
		HTML string `json:"html"`
	}
	if err := json.Unmarshal([]byte(req.FormValue("rich_message")), &rich); err != nil {
		t.Fatal(err)
	}
	if rich.HTML != html {
		t.Fatalf("html %q", rich.HTML)
	}
	f, _, err := req.FormFile("placeholder")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	pngBytes, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pngBytes, placeholderPNG) {
		t.Fatalf("png len %d", len(pngBytes))
	}
}

func TestSendPhoto(t *testing.T) {
	const avatar = "https://avatars.githubusercontent.com/in/1?v=4"
	html := `<img src="` + avatar + `"/><b>Hi</b>`
	var mu sync.Mutex
	var got struct {
		path, ctype string
		raw         []byte
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		got.path = r.URL.Path
		got.ctype = r.Header.Get("Content-Type")
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read: %v", err)
			return
		}
		got.raw = raw
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL, "1:test", "-100")
	if err := c.Send(context.Background(), transport.Message{HTML: html, AvatarURL: avatar}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.HasSuffix(got.path, "/sendRichMessage") || strings.Contains(got.path, "/sendPhoto") {
		t.Fatalf("path %s", got.path)
	}
	if got.ctype != "application/json" {
		t.Fatalf("content-type %s", got.ctype)
	}
	if !bytes.Contains(got.raw, []byte(avatar)) || bytes.Contains(got.raw, placeholderPNG) {
		t.Fatalf("body %s", got.raw)
	}
	var body struct {
		ChatID string `json:"chat_id"`
		Rich   struct {
			HTML  string          `json:"html"`
			Media json.RawMessage `json:"media"`
		} `json:"rich_message"`
	}
	if err := json.Unmarshal(got.raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.ChatID != "-100" || body.Rich.HTML != html || len(body.Rich.Media) != 0 {
		t.Fatalf("body %+v media %s", body, body.Rich.Media)
	}
}

func TestSendWithoutImageIsJSON(t *testing.T) {
	const html = `<p><b>Repository:</b> a/b</p><footer>Sent via sakamoto-bot</footer>`
	var mu sync.Mutex
	var got struct {
		ctype string
		raw   []byte
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		got.ctype = r.Header.Get("Content-Type")
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read: %v", err)
			return
		}
		got.raw = raw
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL, "1:test", "-100")
	if err := c.Send(context.Background(), transport.Message{HTML: html}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got.ctype != "application/json" {
		t.Fatalf("content-type %s", got.ctype)
	}
	if bytes.Contains(got.raw, placeholderPNG) || bytes.Contains(got.raw, []byte("media")) {
		t.Fatalf("body %s", got.raw)
	}
	var body struct {
		ChatID string `json:"chat_id"`
		Rich   struct {
			HTML  string          `json:"html"`
			Media json.RawMessage `json:"media"`
		} `json:"rich_message"`
	}
	if err := json.Unmarshal(got.raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.ChatID != "-100" || body.Rich.HTML != html || len(body.Rich.Media) != 0 {
		t.Fatalf("body %+v media %s", body, body.Rich.Media)
	}
}

func TestEmptyChatNoRequest(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL, "1:test", "")
	err := c.Send(context.Background(), transport.Message{HTML: "hi"})
	if !errors.Is(err, ErrSend) {
		t.Fatalf("err %v", err)
	}
	if strings.Contains(err.Error(), srv.URL) || strings.Contains(err.Error(), "1:test") {
		t.Fatalf("err leaked %v", err)
	}
	if requests != 0 {
		t.Fatalf("requests %d", requests)
	}
}

func TestSendFailureIsErrSend(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"ok":false,"description":"boom"}`)
	}))
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL, "1:test", "-100")
	err := c.Send(context.Background(), transport.Message{HTML: `<img src="tg://photo?id=placeholder"/>`, Placeholder: true})
	if !errors.Is(err, ErrSend) {
		t.Fatalf("err %v", err)
	}
	if strings.Contains(err.Error(), srv.URL) || strings.Contains(err.Error(), "1:test") || strings.Contains(err.Error(), "boom") {
		t.Fatalf("err leaked %v", err)
	}
}

func TestPlaceholderPNG(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(placeholderPNG))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	if b.Dx() != 41 || b.Dy() != 41 {
		t.Fatalf("png %dx%d", b.Dx(), b.Dy())
	}
	assertRGBA(t, img.At(0, 0), 0xd8, 0xdd, 0xe6)
	assertRGBA(t, img.At(20, 13), 0x8b, 0x93, 0xa3)
	assertRGBA(t, img.At(20, 32), 0x8b, 0x93, 0xa3)
}

func assertRGBA(t *testing.T, c color.Color, r, g, b uint32) {
	t.Helper()
	rr, gg, bb, aa := c.RGBA()
	if rr>>8 != r || gg>>8 != g || bb>>8 != b || aa>>8 != 0xff {
		t.Fatalf("pixel %x %x %x %x", rr, gg, bb, aa)
	}
}
