// Package sms sends text messages. Modules depend on the Sender interface; for the MVP the only
// implementation is LogSender, a mock that writes the message to the log. A real provider
// (an adapter over its HTTP API) will implement Sender without changing its callers.
package sms

import (
	"context"
	"log/slog"
	"sync"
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

// Outbox wraps a Sender and remembers the last message sent to each number, so the
// development hook GET /api/dev/sms/latest (and the end-to-end tests through it) can read a
// verification code. Development only: it keeps codes in memory.
type Outbox struct {
	next Sender
	mu   sync.Mutex
	last map[string]string // number → text
}

var _ Sender = (*Outbox)(nil)

func NewOutbox(next Sender) *Outbox {
	return &Outbox{next: next, last: map[string]string{}}
}

// Send passes the message on and remembers it once it was sent.
func (o *Outbox) Send(ctx context.Context, to, text string) error {
	if err := o.next.Send(ctx, to, text); err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.last[to] = text
	return nil
}

// Last returns the last message sent to the number, if any.
func (o *Outbox) Last(to string) (string, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	text, ok := o.last[to]
	return text, ok
}
