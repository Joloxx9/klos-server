package handlers

import (
	"context"
	"errors"
	"net/mail"
	"strings"

	silomail "github.com/Silo-Server/silo-server/internal/mail"
)

// Fork-only: lets an admin tool such as Siloscope send its own messages
// through Silo's SMTP settings, so the SMTP password never leaves Silo.

// AdminEmailStatus reports whether Silo can send email and from which address.
type AdminEmailStatus struct {
	Enabled bool
	From    string
}

type smtpFromReporter interface {
	From(ctx context.Context) (string, bool)
}

// AdminEmailStatus reads the live email settings.
func (h *EmailHandler) AdminEmailStatus(ctx context.Context) AdminEmailStatus {
	if h == nil || h.sender == nil {
		return AdminEmailStatus{}
	}
	if reporter, ok := h.sender.(smtpFromReporter); ok {
		from, enabled := reporter.From(ctx)
		return AdminEmailStatus{Enabled: enabled, From: from}
	}
	return AdminEmailStatus{Enabled: h.sender.Enabled(ctx)}
}

// SendAdminEmail sends one plain message to one recipient, wrapped in the
// server's branded layout. Blank lines separate paragraphs; single line
// breaks are kept.
func (h *EmailHandler) SendAdminEmail(ctx context.Context, to, subject, text string) (AdminEmailTestResult, error) {
	if h == nil || h.sender == nil {
		return AdminEmailTestResult{}, ErrAdminEmailUnavailable
	}
	if _, err := mail.ParseAddress(to); err != nil {
		return AdminEmailTestResult{}, ErrAdminEmailRecipient
	}
	brand := h.brand.Load(ctx)
	var body strings.Builder
	for _, paragraph := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n") {
		if paragraph = strings.TrimSpace(paragraph); paragraph != "" {
			body.WriteString(strings.ReplaceAll(silomail.EmailParagraph(paragraph), "\n", "<br>"))
		}
	}
	err := h.sender.Send(ctx, silomail.Message{
		To:       []string{to},
		Subject:  subject,
		TextBody: text,
		HTMLBody: silomail.RenderLayout(silomail.LayoutOptions{
			Brand:    brand,
			Title:    subject,
			BodyHTML: body.String(),
		}),
		Inline: brand.InlineImages(),
	})
	result := AdminEmailTestResult{OK: err == nil}
	switch {
	case err == nil:
	case errors.Is(err, silomail.ErrNotConfigured):
		return result, ErrAdminEmailUnavailable
	default:
		result.Message = "The mail server did not confirm delivery."
	}
	return result, nil
}
