package sms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go-bootstrap/internal/system/platform/httpx"
)

// EmailRequest defines the notification gateway email payload, mirroring superap-cards-ms.
type EmailRequest struct {
	EmailSender    string   `json:"email_sender"`
	EmailRecipient []string `json:"email_recipient"`
	EmailSubject   string   `json:"email_subject"`
	EmailContent   string   `json:"email_content"`
	EmailCC        []string `json:"email_cc"`
}

// SMSRequest defines the notification gateway SMS payload.
type SMSRequest struct {
	PhoneNumber string `json:"phoneNumber"`
	Message     string `json:"message"`
}

// Sender is the primary interface for dispatching SMS and email notifications.
type Sender interface {
	SendSMS(ctx context.Context, to string, message string) (string, error)
	SendEmail(ctx context.Context, req EmailRequest) (string, error)
}

// Config specifies the connection parameters for the SMS & notification gateway.
type Config struct {
	URL     string
	Timeout time.Duration
}

// Client implements the Sender interface using the Dashen notification gateway HTTP API.
type Client struct {
	baseURL    string
	httpClient *http.Client
	logger     *slog.Logger
}

// NewClient creates a new live gateway client for SMS and email dispatch.
func NewClient(cfg Config, logger *slog.Logger) *Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	baseURL := strings.TrimRight(cfg.URL, "/")

	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: timeout,
		},
		logger: logger,
	}
}

// SendSMS dispatches an SMS message to the given phone number via the /send-sms endpoint.
func (c *Client) SendSMS(ctx context.Context, to string, message string) (string, error) {
	if strings.TrimSpace(to) == "" {
		return "", errors.New("recipient phone number cannot be empty")
	}
	if strings.TrimSpace(message) == "" {
		return "", errors.New("sms message cannot be empty")
	}

	normalizedTo := NormalizePhoneNumber(to)
	maskedTo := MaskPhoneNumber(normalizedTo)

	payload := SMSRequest{
		PhoneNumber: normalizedTo,
		Message:     message,
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal sms payload: %w", err)
	}

	endpoint := c.baseURL + "/send-sms"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBuffer(jsonData))
	if err != nil {
		return "", fmt.Errorf("create sms request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	if reqID := httpx.RequestIDFromContext(ctx); reqID != "" {
		req.Header.Set("X-Request-ID", reqID)
		req.Header.Set("X-Correlation-ID", reqID)
	}

	c.logger.DebugContext(ctx, "sending sms", "to", maskedTo, "endpoint", endpoint)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.logger.ErrorContext(ctx, "failed to send sms", "to", maskedTo, "error", err)
		return "", fmt.Errorf("dispatch sms to %s: %w", maskedTo, err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errMsg := fmt.Sprintf("sms gateway returned status %d: %s", resp.StatusCode, string(bodyBytes))
		c.logger.ErrorContext(ctx, "sms gateway returned non-2xx status", "status", resp.StatusCode, "to", maskedTo, "body", string(bodyBytes))
		return "", errors.New(errMsg)
	}

	result := fmt.Sprintf("SMS sent successfully to %s", maskedTo)
	c.logger.InfoContext(ctx, "sms dispatched successfully", "to", maskedTo, "status", resp.StatusCode)
	return result, nil
}

// SendEmail dispatches an email notification via the /send-email endpoint.
func (c *Client) SendEmail(ctx context.Context, req EmailRequest) (string, error) {
	if len(req.EmailRecipient) == 0 {
		return "", errors.New("email recipients cannot be empty")
	}
	if req.EmailSender == "" {
		req.EmailSender = "SuperAPP@dashenbanksc.com"
	}
	if req.EmailSubject == "" {
		req.EmailSubject = "Your Notification"
	}
	if req.EmailCC == nil {
		req.EmailCC = []string{}
	}

	jsonData, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("marshal email payload: %w", err)
	}

	endpoint := c.baseURL + "/send-email"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBuffer(jsonData))
	if err != nil {
		return "", fmt.Errorf("create email request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	if reqID := httpx.RequestIDFromContext(ctx); reqID != "" {
		httpReq.Header.Set("X-Request-ID", reqID)
		httpReq.Header.Set("X-Correlation-ID", reqID)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("dispatch email: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("email gateway returned status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	return "Email sent successfully", nil
}

// NoOpSender is a safe fallback when no SMS gateway is configured (e.g. in local development).
type NoOpSender struct {
	logger *slog.Logger
}

// NewNoOpSender creates a fallback sender that logs dispatches without making network calls.
func NewNoOpSender(logger *slog.Logger) *NoOpSender {
	return &NoOpSender{logger: logger}
}

func (n *NoOpSender) SendSMS(ctx context.Context, to string, message string) (string, error) {
	maskedTo := MaskPhoneNumber(NormalizePhoneNumber(to))
	n.logger.InfoContext(ctx, "sms gateway not configured -- skipped sms dispatch", "to", maskedTo)
	return fmt.Sprintf("SMS simulated for %s (no gateway configured)", maskedTo), nil
}

func (n *NoOpSender) SendEmail(ctx context.Context, req EmailRequest) (string, error) {
	n.logger.InfoContext(ctx, "email gateway not configured -- skipped email dispatch", "recipients", len(req.EmailRecipient))
	return "Email simulated (no gateway configured)", nil
}
