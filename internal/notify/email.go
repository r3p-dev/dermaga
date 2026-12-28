package notify

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strings"
)

// EmailSender sends plain-text notification emails using Go stdlib net/smtp with TLS or STARTTLS.
// Passwords are never sent over an unencrypted connection, and CRLF is stripped from every header.
// Private addresses are allowed for SMTP (SSRF blocking applies to webhooks only).
type EmailSender struct {
	// TLSConfig is injected only by tests (e.g. trusting a local self-signed cert).
	TLSConfig *tls.Config
}

func stripHeaderCRLF(s string) string {
	r := strings.NewReplacer("\r", "", "\n", "")
	return strings.TrimSpace(r.Replace(s))
}

// Send delivers ev via SMTP using settings. Errors never include the SMTP password or full server reply.
func (e *EmailSender) Send(ctx context.Context, s Settings, ev Event) error {
	if !s.HasSMTP() {
		return errors.New("SMTP is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, SMTPSendTimeout)
	defer cancel()

	addr := fmt.Sprintf("%s:%d", s.SMTPHost, s.SMTPPort)
	tlsCfg := e.TLSConfig
	if tlsCfg == nil {
		tlsCfg = &tls.Config{
			ServerName: s.SMTPHost,
			MinVersion: tls.VersionTLS12,
		}
	}

	dialer := &net.Dialer{Timeout: SMTPConnectTimeout}
	var client *smtp.Client
	var err error

	if s.SMTPPort == 465 {
		conn, dErr := tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
		if dErr != nil {
			return errors.New("failed to connect to SMTP server over TLS")
		}
		if deadline, ok := ctx.Deadline(); ok {
			_ = conn.SetDeadline(deadline)
		}
		client, err = smtp.NewClient(conn, s.SMTPHost)
		if err != nil {
			_ = conn.Close()
			return errors.New("failed to initialize SMTP session")
		}
	} else {
		conn, dErr := dialer.DialContext(ctx, "tcp", addr)
		if dErr != nil {
			return errors.New("failed to connect to SMTP server")
		}
		if deadline, ok := ctx.Deadline(); ok {
			_ = conn.SetDeadline(deadline)
		}
		client, err = smtp.NewClient(conn, s.SMTPHost)
		if err != nil {
			_ = conn.Close()
			return errors.New("failed to initialize SMTP session")
		}
		if ok, _ := client.Extension("STARTTLS"); !ok {
			_ = client.Close()
			return errors.New("SMTP server does not support STARTTLS; refusing to send without encryption")
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			_ = client.Close()
			return errors.New("SMTP STARTTLS handshake failed")
		}
	}
	defer func() { _ = client.Close() }()

	if s.SMTPUsername != "" {
		auth := smtp.PlainAuth("", s.SMTPUsername, s.SMTPPassword, s.SMTPHost)
		if err := client.Auth(auth); err != nil {
			return errors.New("SMTP authentication failed")
		}
	}

	from := stripHeaderCRLF(s.SMTPFrom)
	to := stripHeaderCRLF(s.SMTPTo)
	subject := stripHeaderCRLF(ev.Title)

	if err := client.Mail(from); err != nil {
		return errors.New("SMTP rejected sender address")
	}
	if err := client.Rcpt(to); err != nil {
		return errors.New("SMTP rejected recipient address")
	}

	w, err := client.Data()
	if err != nil {
		return errors.New("SMTP rejected message data")
	}

	var msg strings.Builder
	fmt.Fprintf(&msg, "From: %s\r\n", from)
	fmt.Fprintf(&msg, "To: %s\r\n", to)
	fmt.Fprintf(&msg, "Subject: %s\r\n", subject)
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	msg.WriteString("\r\n")
	msg.WriteString(ev.Title)
	if ev.Detail != "" {
		msg.WriteString("\n\n")
		msg.WriteString(ev.Detail)
	}
	if ev.Href != "" {
		msg.WriteString("\n\n")
		msg.WriteString(ev.Href)
	}
	if ev.LogTail != "" {
		msg.WriteString("\n\n---\n")
		msg.WriteString(ev.LogTail)
	}
	msg.WriteString("\r\n")

	if _, err := w.Write([]byte(msg.String())); err != nil {
		_ = w.Close()
		return errors.New("failed to write SMTP message")
	}
	if err := w.Close(); err != nil {
		return errors.New("SMTP rejected message body")
	}
	_ = client.Quit()
	return nil
}
