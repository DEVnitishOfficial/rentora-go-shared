// Package logger writes JSON logs and hides personal data by field name.
package logger

import (
	"context"
	"io"
	"log/slog"
	"strings"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/requestid"
)

const redacted = "[redacted]"

// sensitive lists field names whose values never reach the logs. Matching
// ignores case, "_" and "-". It works on slog attributes only: it cannot see
// inside a struct or a message string, so never log those with personal data.
var sensitive = map[string]bool{
	"aadhaar": true, "aadhaarnumber": true, "aadhar": true, "aadharnumber": true,
	"pan": true, "pannumber": true, "idnumber": true, "documentnumber": true,
	"phone": true, "phonenumber": true, "mobile": true, "email": true,
	"address": true, "emergencycontact": true, "upiid": true, "vpa": true,
	"password": true, "secret": true, "clientsecret": true, "otp": true,
	"token": true, "accesstoken": true, "refreshtoken": true, "idtoken": true,
	"authorization": true, "cookie": true, "documenturl": true, "presignedurl": true,
}

var normalize = strings.NewReplacer("_", "", "-", "")

// New returns a JSON logger that tags every line with the service name.
func New(w io.Writer, service string, level slog.Level) *slog.Logger {
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if sensitive[normalize.Replace(strings.ToLower(a.Key))] {
				return slog.String(a.Key, redacted)
			}
			return a
		},
	})
	return slog.New(contextHandler{h}).With("service", service)
}

// contextHandler adds the request ID carried by the context.
type contextHandler struct{ slog.Handler }

func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := requestid.From(ctx); id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	return h.Handler.Handle(ctx, r)
}

func (h contextHandler) WithAttrs(a []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(a)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(name)}
}
