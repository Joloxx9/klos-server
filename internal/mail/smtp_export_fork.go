package mail

import "context"

// SMTPExport is the full outbound email configuration, password included.
type SMTPExport struct {
	Enabled     bool
	Host        string
	Port        int
	Security    string
	Username    string
	Password    string
	FromAddress string
	FromName    string
}

// Export returns the live SMTP settings. Fork-only: Siloscope keeps its own
// copy so it can still email users while Silo is down.
func (s *SMTPSender) Export(ctx context.Context) (SMTPExport, error) {
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return SMTPExport{}, err
	}
	return SMTPExport{
		Enabled:     true,
		Host:        cfg.host,
		Port:        cfg.port,
		Security:    cfg.security,
		Username:    cfg.username,
		Password:    cfg.password,
		FromAddress: cfg.fromAddress,
		FromName:    cfg.fromName,
	}, nil
}
