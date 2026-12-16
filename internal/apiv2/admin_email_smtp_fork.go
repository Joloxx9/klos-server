package apiv2

import (
	"context"

	silomail "github.com/Silo-Server/silo-server/internal/mail"
)

// Fork-only: admin tools such as Siloscope copy Silo's SMTP settings so they
// can still email users while Silo is down. The password is included, so the
// route is limited to acting administrators.

// AdminSMTPSettingsService is implemented by handlers.EmailHandler.
type AdminSMTPSettingsService interface {
	AdminSMTPSettings(context.Context) (silomail.SMTPExport, error)
}

type AdminSMTPSettingsResponse struct {
	Enabled     bool   `json:"enabled"`
	Host        string `json:"host,omitempty"`
	Port        int    `json:"port,omitempty"`
	Security    string `json:"security,omitempty"`
	Username    string `json:"username,omitempty"`
	Password    string `json:"password,omitempty"`
	FromAddress string `json:"from_address,omitempty"`
	FromName    string `json:"from_name,omitempty"`
}
type AdminSMTPSettingsOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         AdminSMTPSettingsResponse
}

func registerAdminEmailSMTP(reg *Registry) {
	op := Operation{Operation: humaOp("GET", Prefix+"/admin/email/smtp", "getAdminSMTPSettings", "admin-settings", "Read the live outbound email settings, password included, for an admin tool that sends its own email."), Class: ClassActingAdmin, ServiceBacked: true}
	Register(reg, op, func(ctx context.Context, _ *struct{}) (*AdminSMTPSettingsOutput, error) {
		out := &AdminSMTPSettingsOutput{CacheControl: "no-store"}
		service, ok := reg.deps.AdminEmailTests.(AdminSMTPSettingsService)
		if !ok {
			return out, nil
		}
		settings, err := service.AdminSMTPSettings(ctx)
		if err != nil {
			return nil, NewProblem(TypeInternalError, "Email settings could not be read")
		}
		out.Body = AdminSMTPSettingsResponse{Enabled: settings.Enabled, Host: settings.Host, Port: settings.Port, Security: settings.Security,
			Username: settings.Username, Password: settings.Password, FromAddress: settings.FromAddress, FromName: settings.FromName}
		return out, nil
	})
}
