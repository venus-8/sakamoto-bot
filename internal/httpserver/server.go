// Package httpserver is the process HTTP server: routes, timeouts, shutdown.
package httpserver

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"service/internal/config"
	"service/internal/githubhook"
	"service/internal/notifyconfig"
	"service/internal/telegram"
)

const (
	maxBody = 1 << 20

	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	// writeTimeout covers the handler. The Telegram calls share one telegram.SendTimeout.
	writeTimeout = 30 * time.Second
	idleTimeout  = 60 * time.Second
)

// Server is the HTTP listener.
type Server struct {
	http *http.Server
}

// New builds a server with the configured timeouts. Probes are unauthenticated.
func New(cfg config.Config, log *slog.Logger) *Server {
	return &Server{
		http: &http.Server{
			Addr:              cfg.ListenAddr,
			Handler:           Handler(cfg, log),
			ReadHeaderTimeout: readHeaderTimeout,
			ReadTimeout:       readTimeout,
			WriteTimeout:      writeTimeout,
			IdleTimeout:       idleTimeout,
		},
	}
}

// Handler is the route mux. Tests call it without binding a port.
func Handler(cfg config.Config, log *slog.Logger) http.Handler {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	h := &handler{
		secret: cfg.GitHubWebhookSecret,
		dedup:  &githubhook.Dedup{},
		notify: cfg.Notify,
		tokens: cfg.Tokens,
		base:   cfg.TelegramAPIBase,
		log:    log,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("POST /hooks/github", h.github)
	return mux
}

// Serve accepts connections until Shutdown. http.ErrServerClosed is returned as nil.
func (s *Server) Serve(ln net.Listener) error {
	err := s.http.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown stops accepting connections and waits for in-flight handlers.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.http.Shutdown(ctx)
}

type handler struct {
	secret string
	dedup  *githubhook.Dedup
	notify notifyconfig.Config
	tokens map[string]string
	base   string
	log    *slog.Logger
}

func (h *handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeText(w, http.StatusOK, "ok")
}

func (h *handler) github(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if errors.Is(err, errTooLarge) {
		writeText(w, http.StatusRequestEntityTooLarge, "too large")
		return
	}
	if err != nil {
		writeText(w, http.StatusBadRequest, "bad request")
		return
	}
	if !githubhook.ValidSignature(h.secret, r.Header.Get("X-Hub-Signature-256"), body) {
		writeText(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	event := r.Header.Get("X-GitHub-Event")
	delivery := r.Header.Get("X-GitHub-Delivery")
	if event == "" || delivery == "" {
		writeText(w, http.StatusBadRequest, "bad request")
		return
	}
	repo, ref := notifyconfig.DeliveryFacts(body)
	if h.dedup.Has(delivery) {
		h.logDelivery(slog.LevelInfo, event, repo, ref, delivery, "duplicate", "")
		writeText(w, http.StatusOK, "ok")
		return
	}
	dests := h.notify.Destinations(event, body)
	ctx, cancel := context.WithTimeout(r.Context(), telegram.SendTimeout)
	defer cancel()
	if err := h.fanout(ctx, event, body, dests); err != nil {
		// err stays out of the log: a client error can carry the token URL.
		h.logDelivery(slog.LevelError, event, repo, ref, delivery, "send_failed", "")
		writeText(w, http.StatusBadGateway, "bad gateway")
		return
	}
	// After every send is ok, or when nothing matched, so a 502 stays retryable.
	// GitHub repeats the same delivery id.
	h.dedup.Add(delivery)
	outcome := "no_match"
	channels := ""
	if len(dests) > 0 {
		outcome = "sent"
		channels = channelList(dests)
	}
	h.logDelivery(slog.LevelInfo, event, repo, ref, delivery, outcome, channels)
	writeText(w, http.StatusOK, "ok")
}

// logDelivery writes one delivery line. channels is recorded only when outcome is sent.
// A failed send does not pass its error: the value can carry the token URL.
func (h *handler) logDelivery(level slog.Level, event, repo, ref, delivery, outcome, channels string) {
	args := []any{
		"event", event,
		"repo", repo,
		"ref", ref,
		"delivery", delivery,
		"outcome", outcome,
	}
	if outcome == "sent" {
		args = append(args, "channels", channels)
	}
	h.log.Log(context.Background(), level, "delivery", args...)
}

func channelList(dests []notifyconfig.Destination) string {
	ids := make([]string, len(dests))
	for i, d := range dests {
		ids[i] = d.Channel
	}
	return strings.Join(ids, ",")
}

// fanout renders and sends to each destination under ctx. One error fails the delivery.
// A render error is returned like a send error and is not logged.
// Zero destinations is success and does not call Telegram.
func (h *handler) fanout(ctx context.Context, event string, body []byte, dests []notifyconfig.Destination) error {
	if len(dests) == 0 {
		return nil
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(dests))
	for _, d := range dests {
		wg.Add(1)
		go func(d notifyconfig.Destination) {
			defer wg.Done()
			msg, err := githubhook.Render(d.Template, d.Image, event, body)
			if err != nil {
				errs <- err
				return
			}
			client := telegram.NewClient(h.base, h.tokens[d.TokenEnv], d.ChatID)
			if err := client.Send(ctx, msg); err != nil {
				errs <- err
			}
		}(d)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

var errTooLarge = errors.New("body too large")

func readBody(r *http.Request) ([]byte, error) {
	defer func() { _ = r.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxBody {
		return nil, errTooLarge
	}
	return b, nil
}

func writeText(w http.ResponseWriter, code int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, body)
}
