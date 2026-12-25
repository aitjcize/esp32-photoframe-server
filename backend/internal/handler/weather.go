package handler

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

// Places finds a town for the weather overlay, which wants coordinates.
// GET /api/weather/places?q=paris -> [{name, region, country, lat, lon}]
func (h *ImageHandler) Places(c echo.Context) error {
	q := strings.TrimSpace(c.QueryParam("q"))
	if q == "" {
		return respondError(c, http.StatusBadRequest, "q is required")
	}
	places, err := h.weather.Places(q)
	if err != nil {
		return respondError(c, http.StatusBadGateway, "could not search for places: "+err.Error())
	}
	return c.JSON(http.StatusOK, places)
}
