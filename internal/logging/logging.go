// Package logging builds the process logger. Every line is JSON on stdout.
package logging

import (
	"log/slog"
	"os"
)

// New returns a JSON logger tagged with the process name.
func New(service string, level slog.Level) *slog.Logger {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	return slog.New(handler).With("service", service)
}
