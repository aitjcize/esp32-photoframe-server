package handler

import (
	"bytes"
	"image/jpeg"
	"log"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
)

// AIHandler makes pictures with the server's own API keys, which it never
// hands out.
type AIHandler struct {
	ai *service.AIGenerationService
}

func NewAIHandler(ai *service.AIGenerationService) *AIHandler {
	return &AIHandler{ai: ai}
}

// maxPromptBytes is about what the services themselves take.
const maxPromptBytes = 32000

// Generate answers with the picture itself, as a JPEG. Nothing is kept.
// POST /api/ai/generate
func (h *AIHandler) Generate(c echo.Context) error {
	var req struct {
		Provider    string `json:"provider"`
		Model       string `json:"model"`
		Prompt      string `json:"prompt"`
		Orientation string `json:"orientation"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return respondError(c, http.StatusBadRequest, "prompt required")
	}
	if len(prompt) > maxPromptBytes {
		return respondError(c, http.StatusBadRequest, "the prompt is too long")
	}
	if req.Provider != "openai" && req.Provider != "google" {
		return respondError(c, http.StatusBadRequest, "provider must be openai or google")
	}
	if req.Orientation != "" && req.Orientation != "landscape" && req.Orientation != "portrait" {
		return respondError(c, http.StatusBadRequest, "orientation must be landscape or portrait")
	}
	img, err := h.ai.GenerateImage(c.Request().Context(), service.AIRequest{
		Provider: req.Provider, Model: req.Model, Prompt: prompt,
		Portrait: req.Orientation == "portrait",
		// For no frame in particular: enough for the largest supported panel
		Width: 1600, Height: 1200,
	})
	if err != nil {
		log.Printf("AI generation: %v", err)
		return respondError(c, http.StatusBadGateway, err.Error())
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 92}); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to encode the picture")
	}
	return c.Blob(http.StatusOK, "image/jpeg", out.Bytes())
}
