package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"go-bootstrap/internal/system/config"
	apperrors "go-bootstrap/internal/system/errors"
	"go-bootstrap/internal/system/platform/crypto"
	"go-bootstrap/internal/system/platform/httpx"
)

type CryptoHandler struct {
	config config.Config
	logger *slog.Logger
}

func NewCryptoHandler(cfg config.Config, logger *slog.Logger) *CryptoHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &CryptoHandler{
		config: cfg,
		logger: logger,
	}
}

func (h *CryptoHandler) RegisterRoutes(router chi.Router) {
	// Encrypt basic auth endpoints
	router.Post("/crypto/encrypt-basic-auth", h.encryptBasicAuth)
	router.Post("/api/v1/crypto/encrypt-basic-auth", h.encryptBasicAuth)

	// Decrypt basic auth endpoints
	router.Post("/crypto/decrypt-basic-auth", h.decryptBasicAuth)
	router.Post("/api/v1/crypto/decrypt-basic-auth", h.decryptBasicAuth)
}

type EncryptBasicAuthRequest struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	SecretKey string `json:"secretKey,omitempty"`
	IV        string `json:"iv,omitempty"`
}

type EncryptBasicAuthResponse struct {
	EncryptedData string `json:"encryptedData"`
}

type DecryptBasicAuthRequest struct {
	EncryptedData string `json:"encryptedData"`
	SecretKey     string `json:"secretKey,omitempty"`
	IV            string `json:"iv,omitempty"`
}

type DecryptBasicAuthResponse struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (h *CryptoHandler) encryptBasicAuth(w http.ResponseWriter, r *http.Request) {
	var req EncryptBasicAuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteApplicationError(w, r, apperrors.InvalidJSON("Invalid request body", err))
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	req.Password = strings.TrimSpace(req.Password)
	if req.Username == "" || req.Password == "" {
		httpx.WriteApplicationError(w, r, apperrors.Validation(apperrors.CodeValidation, "username and password are required", errors.New("missing credentials")))
		return
	}

	secretKey := req.SecretKey
	if secretKey == "" {
		secretKey = h.config.Crypto.PWDSecretKey
	}
	iv := req.IV
	if iv == "" {
		iv = h.config.Crypto.PWDiv
	}

	if secretKey == "" || iv == "" {
		httpx.WriteApplicationError(w, r, apperrors.Validation(apperrors.CodeValidation, "secretKey and iv must be provided in request or configured via CryptoConfig (PWDSecretKey, PWDiv)", errors.New("missing encryption keys")))
		return
	}

	encryptedData, err := crypto.EncryptBasicAuth(req.Username, req.Password, secretKey, iv)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to encrypt basic auth", "error", err)
		httpx.WriteApplicationError(w, r, apperrors.Internal(apperrors.CodeInternal, "encryption failed", err))
		return
	}

	httpx.WriteJSON(w, r, http.StatusOK, EncryptBasicAuthResponse{
		EncryptedData: encryptedData,
	})
}

func (h *CryptoHandler) decryptBasicAuth(w http.ResponseWriter, r *http.Request) {
	var req DecryptBasicAuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteApplicationError(w, r, apperrors.InvalidJSON("Invalid request body", err))
		return
	}

	req.EncryptedData = strings.TrimSpace(req.EncryptedData)
	if req.EncryptedData == "" {
		httpx.WriteApplicationError(w, r, apperrors.Validation(apperrors.CodeValidation, "encryptedData is required", errors.New("missing encryptedData")))
		return
	}

	secretKey := req.SecretKey
	if secretKey == "" {
		secretKey = h.config.Crypto.PWDSecretKey
	}
	iv := req.IV
	if iv == "" {
		iv = h.config.Crypto.PWDiv
	}

	if secretKey == "" || iv == "" {
		httpx.WriteApplicationError(w, r, apperrors.Validation(apperrors.CodeValidation, "secretKey and iv must be provided in request or configured via CryptoConfig (PWDSecretKey, PWDiv)", errors.New("missing encryption keys")))
		return
	}

	username, password, err := crypto.DecryptBasicAuth(req.EncryptedData, secretKey, iv)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to decrypt basic auth", "error", err)
		httpx.WriteApplicationError(w, r, apperrors.Validation(apperrors.CodeValidation, "decryption failed: invalid payload or keys", err))
		return
	}

	httpx.WriteJSON(w, r, http.StatusOK, DecryptBasicAuthResponse{
		Username: username,
		Password: password,
	})
}
