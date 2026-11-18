package observability

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"go-bootstrap/internal/system/config"
)

func TestRedactSensitiveAttr(t *testing.T) {
	tests := []struct {
		name     string
		key      string
		val      string
		expected string
	}{
		{"password key", "password", "supersecret", config.RedactedPlaceholder},
		{"db_password key", "db_password", "topsecret123", config.RedactedPlaceholder},
		{"secret key", "secret", "my-secret-value", config.RedactedPlaceholder},
		{"jwtSecret key", "jwtSecret", "jwt-signing-key", config.RedactedPlaceholder},
		{"token key", "token", "bearer-access-token", config.RedactedPlaceholder},
		{"basicAuth key", "basicAuth", "cipher.iv.tag", config.RedactedPlaceholder},
		{"apikey key", "apiKey", "third-party-api-key", config.RedactedPlaceholder},
		{"pwd key", "pwdSecretKey", "pwd-key-value", config.RedactedPlaceholder},
		{"mongo uri key", "mongo_uri", "mongodb://admin:pass123@localhost:27017/db", "mongodb://admin:******@localhost:27017/db"},
		{"postgres dsn key", "dsn", "host=localhost user=pg password=mypass dbname=app", "host=localhost user=pg password=****** dbname=app"},
		{"safe attribute", "username", "john_doe", "john_doe"},
		{"safe count", "retry_count", "3", "3"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			attr := slog.String(tc.key, tc.val)
			redacted := RedactSensitiveAttr(nil, attr)
			if redacted.Value.String() != tc.expected {
				t.Errorf("key %q: expected %q, got %q", tc.key, tc.expected, redacted.Value.String())
			}
		})
	}
}

func TestNewLoggerRedaction(t *testing.T) {
	var buf bytes.Buffer
	handlerOpts := &slog.HandlerOptions{
		Level:       slog.LevelInfo,
		ReplaceAttr: RedactSensitiveAttr,
	}
	logger := slog.New(slog.NewJSONHandler(&buf, handlerOpts))

	logger.Info("user authentication attempt",
		"username", "admin",
		"password", "p@ssw0rd!",
		"jwt_token", "header.payload.signature",
		"database_url", "postgres://user:secretpass@127.0.0.1:5432/db",
	)

	out := buf.String()

	if strings.Contains(out, "p@ssw0rd!") {
		t.Errorf("raw password leaked in log output: %s", out)
	}
	if strings.Contains(out, "header.payload.signature") {
		t.Errorf("raw token leaked in log output: %s", out)
	}
	if strings.Contains(out, "secretpass") {
		t.Errorf("raw database password leaked in log output: %s", out)
	}
	if !strings.Contains(out, config.RedactedPlaceholder) {
		t.Errorf("expected %s in output, got: %s", config.RedactedPlaceholder, out)
	}
	if !strings.Contains(out, "postgres://user:******@127.0.0.1:5432/db") {
		t.Errorf("expected masked postgres URL in output, got: %s", out)
	}
}
