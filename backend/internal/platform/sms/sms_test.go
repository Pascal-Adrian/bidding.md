package sms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
)

func TestLogSender(t *testing.T) {
	var buf bytes.Buffer
	s := NewLogSender(slog.New(slog.NewJSONHandler(&buf, nil)))
	if err := s.Send(context.Background(), "+37369123456", "Your code is 123456"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("decode log line %q: %v", buf.String(), err)
	}
	if line["to"] != "+37369123456" || line["text"] != "Your code is 123456" {
		t.Errorf("log line = %v; want the recipient and the text", line)
	}
}

// failingSender refuses every message.
type failingSender struct{}

func (failingSender) Send(context.Context, string, string) error { return errors.New("provider down") }

func TestOutbox(t *testing.T) {
	ctx := context.Background()
	o := NewOutbox(NewLogSender(slog.New(slog.NewTextHandler(io.Discard, nil))))
	if _, ok := o.Last("+37369123456"); ok {
		t.Fatal("Last before any message reported one")
	}
	for _, text := range []string{"Your code is 111111", "Your code is 222222"} {
		if err := o.Send(ctx, "+37369123456", text); err != nil {
			t.Fatal(err)
		}
	}
	if got, ok := o.Last("+37369123456"); !ok || got != "Your code is 222222" {
		t.Errorf("Last = %q, %v; want the newest message", got, ok)
	}
	if _, ok := o.Last("+37369000000"); ok {
		t.Error("Last for another number reported a message")
	}

	failing := NewOutbox(failingSender{})
	if err := failing.Send(ctx, "+37369123456", "Your code is 333333"); err == nil {
		t.Fatal("Send through a failing sender succeeded")
	}
	if _, ok := failing.Last("+37369123456"); ok {
		t.Error("a message that wasn't sent was remembered")
	}
}
