package target

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/go-logr/logr"
	"k8s.io/klog/v2"
)

// ConfigureKubernetesLogging routes client-go's klog records to logger and masks target credentials.
// Call it once during CLI startup after resolving the target and before starting Kubernetes requests.
func (t Target) ConfigureKubernetesLogging(logger *slog.Logger) {
	handler := credentialLogHandler{Handler: logger.Handler(), redact: Redactor(t.credentials...)}
	klog.SetLogger(logr.FromSlogHandler(handler))
}

type credentialLogHandler struct {
	slog.Handler
	redact func(string) string
}

func (h credentialLogHandler) Handle(ctx context.Context, record slog.Record) error {
	message := record.Message
	if strings.HasPrefix(message, "refreshing credentials: decoding stdout:") {
		// The decoder may include the raw plugin output, including credentials the target has never seen.
		message = "Unable to decode exec credential plugin output during refresh"
	}
	clean := slog.NewRecord(record.Time, record.Level, h.redact(message), record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		clean.AddAttrs(h.redactAttr(attr))
		return true
	})
	return h.Handler.Handle(ctx, clean)
}

func (h credentialLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	h.Handler = h.Handler.WithAttrs(h.redactAttrs(attrs))
	return h
}

func (h credentialLogHandler) WithGroup(name string) slog.Handler {
	h.Handler = h.Handler.WithGroup(h.redact(name))
	return h
}

func (h credentialLogHandler) redactAttrs(attrs []slog.Attr) []slog.Attr {
	clean := make([]slog.Attr, len(attrs))
	for i, attr := range attrs {
		clean[i] = h.redactAttr(attr)
	}
	return clean
}

func (h credentialLogHandler) redactAttr(attr slog.Attr) slog.Attr {
	attr.Key = h.redact(attr.Key)
	attr.Value = attr.Value.Resolve()
	switch attr.Value.Kind() {
	case slog.KindGroup:
		attr.Value = slog.GroupValue(h.redactAttrs(attr.Value.Group())...)
	case slog.KindAny:
		attr.Value = slog.StringValue(h.redact(fmt.Sprint(attr.Value.Any())))
	default:
		text := attr.Value.String()
		if redacted := h.redact(text); redacted != text {
			attr.Value = slog.StringValue(redacted)
		}
	}
	return attr
}
