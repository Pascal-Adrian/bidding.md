package mail

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeSMTPServer accepts one connection on a random local port, answers just enough SMTP for
// SMTPSender (no STARTTLS) and sends the received envelope and message on the returned channel.
func fakeSMTPServer(t *testing.T) (addr string, got <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	out := make(chan string, 1)

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		reply := func(s string) { conn.Write([]byte(s + "\r\n")) }
		var rec strings.Builder

		reply("220 fake ESMTP")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				reply("250 fake")
			case strings.HasPrefix(cmd, "MAIL"), strings.HasPrefix(cmd, "RCPT"):
				rec.WriteString(strings.TrimSpace(line))
				rec.WriteByte('\n')
				reply("250 ok")
			case cmd == "DATA":
				reply("354 go ahead")
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					rec.WriteString(l)
				}
				reply("250 queued")
			case cmd == "QUIT":
				reply("221 bye")
				out <- rec.String()
				return
			default:
				reply("502 not implemented")
			}
		}
	}()
	return ln.Addr().String(), out
}

func TestSMTPSenderSend(t *testing.T) {
	addr, got := fakeSMTPServer(t)
	s := NewSMTPSender(addr, "bidding.md <no-reply@bidding.md>")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := s.Send(ctx, Message{To: "ana@example.md", Subject: "Codul tău", Body: "Code: 123456\n.dot line\n"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	rec := <-got
	for _, want := range []string{
		"MAIL FROM:<no-reply@bidding.md>",
		"RCPT TO:<ana@example.md>",
		"From: bidding.md <no-reply@bidding.md>\r\n",
		"To: ana@example.md\r\n",
		"Subject: =?utf-8?q?Codul_t=C4=83u?=\r\n", // non-ASCII subject is encoded
		"Content-Type: text/plain; charset=utf-8\r\n",
		"Code: 123456\r\n",
		"..dot line\r\n", // a leading dot is escaped so it can't end DATA early
	} {
		if !strings.Contains(rec, want) {
			t.Errorf("server received no %q in:\n%s", want, rec)
		}
	}
}

func TestMessageBuildRejects(t *testing.T) {
	tests := []struct {
		name string
		m    Message
	}{
		{name: "header injection in subject", m: Message{To: "ana@example.md", Subject: "Hi\r\nBcc: eve@example.md"}},
		{name: "line break in recipient", m: Message{To: "ana@example.md\nBcc: eve@example.md"}},
		{name: "display name as recipient", m: Message{To: "Ana <ana@example.md>"}},
		{name: "not an address", m: Message{To: "ana"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.m.build("x@bidding.md", time.Now()); err == nil {
				t.Error("build accepted the message, want an error")
			}
		})
	}
}

func TestSMTPSenderUnreachable(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close() // nothing listens here any more

	err := NewSMTPSender(addr, "x@bidding.md").Send(context.Background(), Message{To: "ana@example.md", Subject: "s", Body: "b"})
	if err == nil {
		t.Error("Send to a closed port succeeded, want an error")
	}
}
