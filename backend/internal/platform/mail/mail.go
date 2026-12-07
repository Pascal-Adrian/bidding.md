// Package mail sends plain-text email. Modules depend on the Sender interface; SMTPSender is
// the real implementation (Mailpit in development).
package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// Message is one plain-text email to one recipient.
type Message struct {
	To      string // a bare address, e.g. ana@example.md
	Subject string
	Body    string // plain text; "\n" line endings are fine
}

// Sender delivers a message. Implementations must respect ctx's deadline.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// SMTPSender sends through an SMTP server without authentication: Mailpit in development.
// It upgrades to TLS when the server offers STARTTLS. A production relay that needs a login
// will add smtp.Auth here.
type SMTPSender struct {
	addr string // host:port
	from string // From header, e.g. "bidding.md <no-reply@bidding.md>"
}

// Compile-time check that SMTPSender satisfies Sender.
var _ Sender = (*SMTPSender)(nil)

// NewSMTPSender returns a sender for the server at addr. from is checked by config.Validate.
func NewSMTPSender(addr, from string) *SMTPSender {
	return &SMTPSender{addr: addr, from: from}
}

// defaultTimeout bounds a send when ctx has no deadline, so a hung server can't block forever.
const defaultTimeout = 30 * time.Second

// Send delivers m. net/smtp's SendMail takes no context, so Send dials itself and gives the
// connection ctx's deadline; every SMTP command after that fails once the deadline passes.
func (s *SMTPSender) Send(ctx context.Context, m Message) error {
	from, err := mail.ParseAddress(s.from)
	if err != nil {
		return fmt.Errorf("mail: from address: %w", err)
	}
	msg, err := m.build(s.from, time.Now())
	if err != nil {
		return err
	}

	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return fmt.Errorf("mail: dial %s: %w", s.addr, err)
	}
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		conn.Close()
		return fmt.Errorf("mail: set deadline: %w", err)
	}

	host, _, _ := net.SplitHostPort(s.addr)
	c, err := smtp.NewClient(conn, host) // takes ownership of conn
	if err != nil {
		conn.Close()
		return fmt.Errorf("mail: smtp greeting: %w", err)
	}
	defer c.Close()

	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return fmt.Errorf("mail: starttls: %w", err)
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return fmt.Errorf("mail: MAIL FROM: %w", err)
	}
	if err := c.Rcpt(m.To); err != nil {
		return fmt.Errorf("mail: RCPT TO: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("mail: DATA: %w", err)
	}
	// The DATA writer turns "\n" into "\r\n" and escapes lines that start with ".".
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("mail: write message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mail: end DATA: %w", err)
	}
	return c.Quit()
}

// build renders the headers and body. A recipient or subject containing a line break is
// rejected: it could inject extra headers (e.g. a Bcc).
func (m Message) build(from string, now time.Time) ([]byte, error) {
	if strings.ContainsAny(m.To+m.Subject, "\r\n") {
		return nil, errors.New("mail: line break in recipient or subject")
	}
	if addr, err := mail.ParseAddress(m.To); err != nil || addr.Address != m.To {
		return nil, fmt.Errorf("mail: recipient %q is not a bare address", m.To)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\n", from)
	fmt.Fprintf(&b, "To: %s\n", m.To)
	fmt.Fprintf(&b, "Subject: %s\n", mime.QEncoding.Encode("utf-8", m.Subject)) // non-ASCII → =?utf-8?q?…?=
	fmt.Fprintf(&b, "Date: %s\n", now.Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\n\n")
	b.WriteString(m.Body)
	return []byte(b.String()), nil
}
