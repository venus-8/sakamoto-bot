// Package telegram calls the Bot API sendRichMessage method.
package telegram

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"service/internal/transport"
)

//go:embed placeholder.png
var placeholderPNG []byte

// SendTimeout is the send deadline.
const SendTimeout = 10 * time.Second

const placeholderID = "placeholder"

// ErrSend is a Telegram failure that does not include the request URL or token.
var ErrSend = errors.New("telegram send failed")

// Client implements transport.Sender.
var _ transport.Sender = (*Client)(nil)

// Client posts one rich message. The token is part of the path and must not be logged.
// An empty ChatID fails the send without a request.
type Client struct {
	Base   string
	Token  string
	ChatID string
	HTTP   *http.Client
}

// NewClient builds a client that does not follow redirects.
func NewClient(base, token, chatID string) *Client {
	return &Client{
		Base:   base,
		Token:  token,
		ChatID: chatID,
		HTTP: &http.Client{
			Timeout: SendTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

type richBody struct {
	ChatID      string      `json:"chat_id"`
	RichMessage richMessage `json:"rich_message"`
}

type richMessage struct {
	HTML  string      `json:"html"`
	Media []richMedia `json:"media,omitempty"`
}

type richMedia struct {
	ID    string     `json:"id"`
	Media inputPhoto `json:"media"`
}

type inputPhoto struct {
	Type  string `json:"type"`
	Media string `json:"media"`
}

// Send posts sendRichMessage.
// Placeholder is true when the img is the embedded PNG.
// AvatarURL non-empty: JSON, no media array.
// Placeholder: multipart upload of placeholder.png.
// Both false: JSON, no media array, the HTML has no img.
// The returned error is ErrSend or nil. It never contains the URL or the token.
func (c *Client) Send(ctx context.Context, msg transport.Message) error {
	if c.ChatID == "" {
		return ErrSend
	}
	endpoint := strings.TrimRight(c.Base, "/") + "/bot" + c.Token + "/sendRichMessage"
	var (
		body        io.Reader
		contentType string
		err         error
	)
	if msg.AvatarURL == "" && msg.Placeholder {
		body, contentType, err = placeholderBody(c.ChatID, msg.HTML)
	} else {
		body, contentType, err = jsonBody(c.ChatID, msg.HTML)
	}
	if err != nil {
		return ErrSend
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return ErrSend
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := c.http().Do(req)
	if err != nil {
		return ErrSend
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return ErrSend
	}
	if resp.StatusCode != http.StatusOK || !out.OK {
		return ErrSend
	}
	return nil
}

// jsonBody is sendRichMessage as JSON. The media array is omitted.
func jsonBody(chatID, html string) (io.Reader, string, error) {
	payload, err := marshalJSON(richBody{
		ChatID:      chatID,
		RichMessage: richMessage{HTML: html},
	})
	if err != nil {
		return nil, "", err
	}
	return bytes.NewReader(payload), "application/json", nil
}

func placeholderBody(chatID, html string) (io.Reader, string, error) {
	rich, err := marshalJSON(richMessage{
		HTML: html,
		Media: []richMedia{{
			ID:    placeholderID,
			Media: inputPhoto{Type: "photo", Media: "attach://" + placeholderID},
		}},
	})
	if err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("chat_id", chatID); err != nil {
		return nil, "", err
	}
	if err := w.WriteField("rich_message", string(rich)); err != nil {
		return nil, "", err
	}
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", `form-data; name="placeholder"; filename="placeholder.png"`)
	hdr.Set("Content-Type", "image/png")
	part, err := w.CreatePart(hdr)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(placeholderPNG); err != nil {
		return nil, "", err
	}
	contentType := w.FormDataContentType()
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return &buf, contentType, nil
}

func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return NewClient(c.Base, c.Token, c.ChatID).HTTP
}
