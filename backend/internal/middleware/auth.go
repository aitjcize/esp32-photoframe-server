package middleware

import (
	"net/http"
	"strings"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/labstack/echo/v4"
)

// JWTMiddleware admits login sessions only. A frame's device token is refused:
// frames hand it to anyone who can read their config, so it must not reach
// the admin API (settings, connections, devices, tokens).
func JWTMiddleware(authService *service.AuthService) echo.MiddlewareFunc {
	return authMiddleware(authService, func(*service.JWTClaims) bool { return false })
}

// PagesMiddleware admits a key to build pages with, or a login session. What
// it is on must not tell of photos, calendars or the home: an AI agent has it.
func PagesMiddleware(authService *service.AuthService) echo.MiddlewareFunc {
	return authMiddleware(authService, func(claims *service.JWTClaims) bool {
		return claims.Scope == model.ScopePages || claims.Scope == model.ScopeFrames
	})
}

// FramesMiddleware admits a key that also puts pages on frames, or a login
// session. Such a key may know what there is to choose from: the names of
// entities, calendars and albums, but not what is in them.
func FramesMiddleware(authService *service.AuthService) echo.MiddlewareFunc {
	return authMiddleware(authService, func(claims *service.JWTClaims) bool { return claims.Scope == model.ScopeFrames })
}

// WidgetsMiddleware admits a key to make widgets with, or a login session. Such
// a key gets made-up data only.
func WidgetsMiddleware(authService *service.AuthService) echo.MiddlewareFunc {
	return authMiddleware(authService, func(claims *service.JWTClaims) bool { return claims.Scope == model.ScopeWidgets })
}

// DeviceMiddleware admits a frame's device token, or a login session, on the
// few routes a frame needs: fetching its image and syncing its config.
func DeviceMiddleware(authService *service.AuthService) echo.MiddlewareFunc {
	return authMiddleware(authService, func(claims *service.JWTClaims) bool { return claims.Scope == "" })
}

// OptionalToken notes whose token a request carries, and admits it without one.
func OptionalToken(authService *service.AuthService) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if token := extractToken(c); token != "" {
				if claims, err := authService.ValidateToken(token); err == nil && claims.DeviceID > 0 {
					c.Set("device_id", claims.DeviceID)
				}
			}
			return next(c)
		}
	}
}

// authMiddleware admits login sessions, and the keys that admits says.
func authMiddleware(authService *service.AuthService, admits func(*service.JWTClaims) bool) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			tokenString := extractToken(c)
			if tokenString == "" {
				return c.JSON(http.StatusUnauthorized, map[string]string{"error": "missing authentication token"})
			}

			claims, err := authService.ValidateToken(tokenString)
			if err != nil {
				return c.JSON(http.StatusUnauthorized, map[string]string{"error": "invalid authentication token"})
			}
			if claims.IsDevice() && !admits(claims) {
				why := "device tokens can only fetch images and sync config"
				switch claims.Scope {
				case model.ScopePages:
					why = "this token is only for building pages"
				case model.ScopeFrames:
					why = "this token is only for building pages and putting them on frames"
				case model.ScopeWidgets:
					why = "this token is only for making widgets"
				}
				return c.JSON(http.StatusForbidden, map[string]string{"error": why})
			}

			c.Set("token", tokenString)
			c.Set("key_id", claims.KeyID)
			c.Set("scope", claims.Scope)
			c.Set("user_id", claims.UserID)
			c.Set("username", claims.Username)
			if claims.DeviceID > 0 {
				c.Set("device_id", claims.DeviceID)
			}

			return next(c)
		}
	}
}

func extractToken(c echo.Context) string {
	authHeader := c.Request().Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimPrefix(authHeader, "Bearer ")
	}

	token := c.QueryParam("token")
	if token != "" {
		return token
	}

	return ""
}
