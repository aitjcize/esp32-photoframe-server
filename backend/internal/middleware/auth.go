package middleware

import (
	"net/http"
	"strings"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/labstack/echo/v4"
)

// JWTMiddleware admits login sessions only. A frame's device token is refused:
// frames hand it to anyone who can read their config, so it must not reach
// the admin API (settings, connections, devices, tokens).
func JWTMiddleware(authService *service.AuthService) echo.MiddlewareFunc {
	return authMiddleware(authService, false)
}

// DeviceMiddleware admits a frame's device token, or a login session, on the
// few routes a frame needs: fetching its image and syncing its config.
func DeviceMiddleware(authService *service.AuthService) echo.MiddlewareFunc {
	return authMiddleware(authService, true)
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

func authMiddleware(authService *service.AuthService, allowDevice bool) echo.MiddlewareFunc {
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
			if claims.IsDevice() && !allowDevice {
				return c.JSON(http.StatusForbidden, map[string]string{"error": "device tokens can only fetch images and sync config"})
			}

			c.Set("token", tokenString)
			c.Set("key_id", claims.KeyID)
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
