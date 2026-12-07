// Package sms sends text messages. Modules depend on the Sender interface; for the MVP the only
// implementation is LogSender, a mock that writes the message to the log. A real provider
// (an adapter over its HTTP API) will implement Sender without changing its callers.
package sms

import (
	"context"
	"log/slog"
)

// Sender delivers text to a phone number in E.164 form (e.g. +37369123456).
type Sender interface {
	Send(ctx context.Context, to, text string) error
}

// LogSender is the mock Sender: nothing is sent, the message is logged at Info level so a
// developer can read the code from the backend's output. It logs secrets (verification
// codes), so it must not stay in use once real users sign up.
type LogSender struct {
	logger *slog.Logger
}

// Compile-time check that LogSender satisfies Sender.
var _ Sender = (*LogSender)(nil)

func NewLogSender(logger *slog.Logger) *LogSender {
	return &LogSender{logger: logger}
}

func (s *LogSender) Send(ctx context.Context, to, text string) error {
	s.logger.InfoContext(ctx, "sms (mock, not sent)", "to", to, "text", text)
	return nil
}
