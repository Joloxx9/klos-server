package apiv2

import (
	"context"
	"errors"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
)

// Fork-only: admin tools such as Siloscope send their own email through
// Silo's SMTP settings instead of keeping a second copy of the password.

// AdminEmailSendService is implemented by handlers.EmailHandler.
type AdminEmailSendService interface {
	AdminEmailStatus(context.Context) handlers.AdminEmailStatus
	SendAdminEmail(ctx context.Context, to, subject, text string) (handlers.AdminEmailTestResult, error)
}

type AdminEmailStatusResponse struct {
	Enabled bool   `json:"enabled"`
	From    string `json:"from,omitempty"`
}
type AdminEmailStatusOutput struct{ Body AdminEmailStatusResponse }

type AdminEmailSendInput struct {
	Body struct {
		To      string `json:"to" minLength:"1" maxLength:"1024"`
		Subject string `json:"subject" minLength:"1" maxLength:"256"`
		Text    string `json:"text" minLength:"1" maxLength:"20000"`
	}
}

func registerAdminEmailSend(reg *Registry) {
	status := Operation{Operation: humaOp("GET", Prefix+"/admin/email/status", "getAdminEmailStatus", "admin-settings", "Report whether outbound email is configured and the sender address."), Class: ClassActingAdmin, ServiceBacked: true}
	Register(reg, status, func(ctx context.Context, _ *struct{}) (*AdminEmailStatusOutput, error) {
		service, ok := reg.deps.AdminEmailTests.(AdminEmailSendService)
		if !ok {
			return &AdminEmailStatusOutput{}, nil
		}
		result := service.AdminEmailStatus(ctx)
		return &AdminEmailStatusOutput{Body: AdminEmailStatusResponse{Enabled: result.Enabled, From: result.From}}, nil
	})

	send := Operation{Operation: humaOp("POST", Prefix+"/admin/email/send", "sendAdminEmail", "admin-settings", "Send one plain message to one recipient through the server's SMTP settings, synchronously. No automatic retry or replay identity."), Class: ClassActingAdmin, DemoRestricted: true, ServiceBacked: true, RetrySafety: RetrySafetyNonRetryable}
	Register(reg, send, func(ctx context.Context, in *AdminEmailSendInput) (*AdminEmailTestOutput, error) {
		service, ok := reg.deps.AdminEmailTests.(AdminEmailSendService)
		if !ok {
			return nil, unavailable("email")
		}
		result, err := service.SendAdminEmail(ctx, in.Body.To, in.Body.Subject, in.Body.Text)
		switch {
		case errors.Is(err, handlers.ErrAdminEmailUnavailable):
			return nil, unavailable("email")
		case errors.Is(err, handlers.ErrAdminEmailRecipient):
			return nil, NewProblem(TypeValidationFailed, "A valid recipient address is required")
		case err != nil:
			return nil, NewProblem(TypeInternalError, "Email could not be sent")
		}
		return &AdminEmailTestOutput{Body: AdminEmailTestResponse{OK: result.OK, DurationMS: result.DurationMS, Message: result.Message}}, nil
	})
}
