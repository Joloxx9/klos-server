package handlers

import (
	"context"
	"errors"

	silomail "github.com/Silo-Server/silo-server/internal/mail"
)

type smtpExporter interface {
	Export(ctx context.Context) (silomail.SMTPExport, error)
}

// AdminSMTPSettings returns the live SMTP settings, password included.
// Fork-only: Siloscope copies them so it can send while Silo is down. Email
// that is off or incomplete reads as Enabled false, not as an error.
func (h *EmailHandler) AdminSMTPSettings(ctx context.Context) (silomail.SMTPExport, error) {
	if h == nil || h.sender == nil {
		return silomail.SMTPExport{}, nil
	}
	exporter, ok := h.sender.(smtpExporter)
	if !ok {
		return silomail.SMTPExport{}, nil
	}
	settings, err := exporter.Export(ctx)
	if errors.Is(err, silomail.ErrNotConfigured) {
		return silomail.SMTPExport{}, nil
	}
	return settings, err
}
