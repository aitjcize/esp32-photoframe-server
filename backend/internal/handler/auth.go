package handler

import (
	"errors"
	"net/http"
	"slices"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/labstack/echo/v4"
)

type AuthHandler struct {
	authService *service.AuthService
	settings    *service.SettingsService
}

func NewAuthHandler(authService *service.AuthService, settings *service.SettingsService) *AuthHandler {
	return &AuthHandler{authService: authService, settings: settings}
}

// RotateJWTSecret generates a brand-new signing secret, invalidating ALL tokens
// (the admin will be logged out and every device token must be regenerated).
// POST /api/auth/rotate-secret
func (h *AuthHandler) RotateJWTSecret(c echo.Context) error {
	if err := h.authService.RotateSecret(func(secret string) error {
		return h.settings.Set("jwt_secret", secret)
	}); err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (h *AuthHandler) Login(c echo.Context) error {
	var req loginRequest
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	token, err := h.authService.Login(req.Username, req.Password, c.Request().UserAgent(), c.RealIP())
	if err != nil {
		return respondError(c, http.StatusUnauthorized, err.Error())
	}

	return c.JSON(http.StatusOK, map[string]string{"token": token})
}

// Refresh trades a login session's token for a new one, so a client in regular
// use is never signed out.
// POST /api/auth/refresh
func (h *AuthHandler) Refresh(c echo.Context) error {
	current, ok := c.Get("token").(string)
	if !ok {
		return respondError(c, http.StatusUnauthorized, "missing authentication token")
	}
	token, err := h.authService.RefreshSession(current)
	if errors.Is(err, service.ErrSessionRevoked) {
		return respondError(c, http.StatusUnauthorized, err.Error())
	}
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "could not refresh the session")
	}
	return c.JSON(http.StatusOK, map[string]string{"token": token})
}

func (h *AuthHandler) Register(c echo.Context) error {
	// Check if initialization is allowed
	count, err := h.authService.UserCount()
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "database error")
	}

	// Only allow registration if no users exist
	if count > 0 {
		return respondError(c, http.StatusForbidden, "setup already completed")
	}

	var req loginRequest
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	if req.Username == "" || req.Password == "" {
		return respondError(c, http.StatusBadRequest, "username and password required")
	}

	if err := h.authService.Register(req.Username, req.Password); err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}

	// Auto-login after register
	token, _ := h.authService.Login(req.Username, req.Password, c.Request().UserAgent(), c.RealIP())

	return c.JSON(http.StatusOK, map[string]string{"message": "user created", "token": token})
}

func (h *AuthHandler) GetStatus(c echo.Context) error {
	count, err := h.authService.UserCount()
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "database error")
	}

	return c.JSON(http.StatusOK, map[string]bool{
		"initialized": count > 0,
	})
}

func (h *AuthHandler) GenerateDeviceToken(c echo.Context) error {
	userID, ok := c.Get("user_id").(uint)
	if !ok {
		return respondError(c, http.StatusUnauthorized, "user id not found in context")
	}
	username, ok := c.Get("username").(string)
	if !ok {
		return respondError(c, http.StatusUnauthorized, "username not found in context")
	}

	var req struct {
		Name     string `json:"name"`
		DeviceID *uint  `json:"device_id"`
		Scope    string `json:"scope"` // "pages", "frames" or "widgets" for an agent, or none for a frame
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	if req.Name == "" {
		req.Name = "Device Token"
	}

	var token string
	var err error
	switch {
	case req.Scope == "":
		token, err = h.authService.GenerateDeviceToken(userID, username, req.Name, req.DeviceID)
	case slices.Contains([]string{model.ScopePages, model.ScopeFrames, model.ScopeWidgets}, req.Scope) && req.DeviceID == nil:
		token, err = h.authService.GenerateAgentToken(userID, username, req.Name, req.Scope)
	default:
		return respondError(c, http.StatusBadRequest, "scope must be \"pages\", \"frames\" or \"widgets\" without a frame, or empty")
	}
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to generate token")
	}

	return c.JSON(http.StatusOK, map[string]string{"token": token})
}

func (h *AuthHandler) UpdateTokenDevice(c echo.Context) error {
	userID, ok := c.Get("user_id").(uint)
	if !ok {
		return respondError(c, http.StatusUnauthorized, "user id not found in context")
	}

	var req struct {
		ID       uint  `param:"id"`
		DeviceID *uint `json:"device_id"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	err := h.authService.UpdateTokenDevice(userID, req.ID, req.DeviceID)
	if errors.Is(err, service.ErrTokenNotFound) {
		return respondError(c, http.StatusNotFound, err.Error())
	}
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to update token")
	}

	return c.JSON(http.StatusOK, map[string]string{"message": "token updated"})
}

func (h *AuthHandler) ListTokens(c echo.Context) error {
	userID, ok := c.Get("user_id").(uint)
	if !ok {
		return respondError(c, http.StatusUnauthorized, "user id not found in context")
	}

	tokens, err := h.authService.ListTokens(userID)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to list tokens")
	}

	return c.JSON(http.StatusOK, tokens)
}

func (h *AuthHandler) RevokeToken(c echo.Context) error {
	userID, ok := c.Get("user_id").(uint)
	if !ok {
		return respondError(c, http.StatusUnauthorized, "user id not found in context")
	}

	var req struct {
		ID uint `param:"id"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	if err := h.authService.RevokeToken(userID, req.ID); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to revoke token")
	}

	return c.JSON(http.StatusOK, map[string]string{"message": "token revoked"})
}

func (h *AuthHandler) ListSessions(c echo.Context) error {
	userID, ok := c.Get("user_id").(uint)
	if !ok {
		return respondError(c, http.StatusUnauthorized, "user id not found in context")
	}

	sessions, err := h.authService.ListSessions(userID)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to list sessions")
	}

	return c.JSON(http.StatusOK, sessions)
}

func (h *AuthHandler) RevokeSession(c echo.Context) error {
	userID, ok := c.Get("user_id").(uint)
	if !ok {
		return respondError(c, http.StatusUnauthorized, "user id not found in context")
	}

	var req struct {
		ID uint `param:"id"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	if err := h.authService.RevokeSession(userID, req.ID); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to revoke session")
	}

	return c.JSON(http.StatusOK, map[string]string{"message": "session revoked"})
}

func (h *AuthHandler) UpdateAccount(c echo.Context) error {
	userID, ok := c.Get("user_id").(uint)
	if !ok {
		return respondError(c, http.StatusUnauthorized, "user id not found in context")
	}

	var req struct {
		OldPassword string `json:"old_password"`
		NewUsername string `json:"new_username"`
		NewPassword string `json:"new_password"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	if req.OldPassword == "" {
		return respondError(c, http.StatusBadRequest, "current password is required")
	}

	session, _ := c.Get("key_id").(uint)
	if err := h.authService.UpdateAccount(userID, session, req.OldPassword, req.NewUsername, req.NewPassword); err != nil {
		return respondError(c, http.StatusBadRequest, err.Error())
	}

	return c.JSON(http.StatusOK, map[string]string{"message": "account updated successfully"})
}
