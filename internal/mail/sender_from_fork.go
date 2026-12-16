package mail

import (
	"context"
	"net/mail"
)

// From reports the sender address Silo uses when email is configured and on.
// Fork-only: Siloscope shows it before sending through Silo.
func (s *SMTPSender) From(ctx context.Context) (string, bool) {
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return "", false
	}
	return (&mail.Address{Name: cfg.fromName, Address: cfg.fromAddress}).String(), true
}
