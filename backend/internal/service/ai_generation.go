package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
)

type AIGenerationService struct {
	settings *SettingsService
}

func NewAIGenerationService(settings *SettingsService) *AIGenerationService {
	return &AIGenerationService{settings: settings}
}

// AIRequest is one picture to make.
type AIRequest struct {
	Provider string
	Model    string
	Prompt   string
	Portrait bool
	// The panel it is for, which decides how many pixels are worth asking for
	Width, Height int
}

// Generate makes the picture device is set up to show.
func (s *AIGenerationService) Generate(device *model.Device) (image.Image, error) {
	fmt.Printf("AI Generation: device=%s, provider=%s, model=%s, prompt=%s\n",
		device.Name, device.AIProvider, device.AIModel, device.AIPrompt)

	if device.AIPrompt == "" {
		return nil, fmt.Errorf("AI prompt not configured for device %s", device.Name)
	}

	provider := device.AIProvider
	modelName := device.AIModel

	if provider == "" {
		return nil, fmt.Errorf("AI provider not configured for device %s", device.Name)
	}
	if modelName == "" {
		return nil, fmt.Errorf("AI model not configured for device %s", device.Name)
	}

	isPortrait := device.Height > device.Width
	if device.Orientation == "portrait" {
		isPortrait = true
	} else if device.Orientation == "landscape" {
		isPortrait = false
	}

	// For grayscale (GC16) panels, nudge the model toward tonal imagery so the
	// result holds up after dithering to gray instead of muddying full color.
	prompt := device.AIPrompt
	if device.IsGrayscale() {
		prompt += " Black and white, grayscale, high tonal contrast."
	}

	return s.GenerateImage(context.Background(), AIRequest{
		Provider: provider, Model: modelName, Prompt: prompt,
		Portrait: isPortrait, Width: device.Width, Height: device.Height,
	})
}

// GenerateImage makes a picture with the server's API key for r.Provider, for
// as long as ctx lasts.
func (s *AIGenerationService) GenerateImage(ctx context.Context, r AIRequest) (image.Image, error) {
	modelName := CurrentAIModel(r.Provider, r.Model)
	switch r.Provider {
	case "openai":
		return s.generateOpenAI(ctx, r.Prompt, modelName, r.Portrait)
	case "google":
		return s.generateGemini(ctx, r.Prompt, modelName, r.Portrait, r.Width, r.Height)
	default:
		return nil, fmt.Errorf("unsupported AI provider: %s", r.Provider)
	}
}

// apiErrorText is what a provider said went wrong, without the JSON around it.
func apiErrorText(body []byte) string {
	var said struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &said) == nil && said.Error.Message != "" {
		return said.Error.Message
	}
	const most = 300
	if text := []rune(string(body)); len(text) > most {
		return string(text[:most]) + "…"
	}
	return string(body)
}

// maxAIReply holds a picture in base64.
const maxAIReply = 2 * imageops.MaxImageBytes

// The image models offered, and the defaults (the webapp's lists match).
const (
	DefaultOpenAIModel = "gpt-image-2.6-flare"
	DefaultGeminiModel = "gemini-nano-banana-3"
)

// Gemini models that take imageConfig.imageSize (1K/2K/4K)
var geminiImageSizeModels = map[string]bool{
	"gemini-nano-banana-3":   true,
	"gemini-nano-banana-2.1": true,
	"gemini-3.1-flash-image": true,
	"gemini-3-pro-image":     true,
}

// Model IDs the providers have shut down (or soon will): a device still set to
// one gets the provider's current default instead of a failing request.
var retiredAIModels = map[string]bool{
	"dall-e-2":                       true,
	"dall-e-3":                       true,
	"gpt-image-1":                    true,
	"gpt-image-1-mini":               true,
	"gpt-image-1.5":                  true,
	"gpt-image-2":                    true,
	"gemini-2.5-flash-image":         true,
	"gemini-3.1-flash-image-preview": true,
	"gemini-3-pro-image-preview":     true,
}

// CurrentAIModel is the model to request for a device set to modelName.
func CurrentAIModel(provider, modelName string) string {
	if modelName != "" && !retiredAIModels[modelName] {
		return modelName
	}
	if provider == "google" {
		return DefaultGeminiModel
	}
	return DefaultOpenAIModel
}

func (s *AIGenerationService) generateOpenAI(ctx context.Context, prompt, modelName string, isPortrait bool) (image.Image, error) {
	apiKey, err := s.settings.Get("openai_api_key")
	if err != nil || apiKey == "" {
		return nil, fmt.Errorf("OpenAI API key not configured")
	}

	size := "1536x1024"
	if isPortrait {
		size = "1024x1536"
	}

	body := map[string]interface{}{
		"model":  modelName,
		"prompt": prompt,
		"n":      1,
		"size":   size,
		// Medium: the picture is dithered down to the panel's few colours,
		// where high mostly adds cost
		"quality": "medium",
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	fmt.Printf("OpenAI request: %s\n", string(jsonBody))

	client := &http.Client{Timeout: 120 * time.Second}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.openai.com/v1/images/generations", bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("OpenAI API request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxAIReply))
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	fmt.Printf("OpenAI response status: %d\n", resp.StatusCode)

	if resp.StatusCode != http.StatusOK {
		fmt.Printf("OpenAI error response: %s\n", string(respBody))
		return nil, fmt.Errorf("OpenAI API error %d: %s", resp.StatusCode, apiErrorText(respBody))
	}

	var result struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	if len(result.Data) == 0 {
		return nil, fmt.Errorf("no image data in OpenAI response")
	}

	var imgData []byte
	if result.Data[0].B64JSON != "" {
		imgData, err = base64.StdEncoding.DecodeString(result.Data[0].B64JSON)
		if err != nil {
			return nil, fmt.Errorf("failed to decode base64 image: %w", err)
		}
	} else if result.Data[0].URL != "" {
		imgReq, err := http.NewRequestWithContext(ctx, "GET", result.Data[0].URL, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to download image from URL: %w", err)
		}
		imgResp, err := client.Do(imgReq)
		if err != nil {
			return nil, fmt.Errorf("failed to download image from URL: %w", err)
		}
		defer imgResp.Body.Close()
		imgData, err = imageops.ReadLimited(imgResp.Body)
		if err != nil {
			return nil, fmt.Errorf("failed to read image data: %w", err)
		}
	} else {
		return nil, fmt.Errorf("no image data in OpenAI response")
	}

	img, _, err := imageops.Decode(bytes.NewReader(imgData))
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}

	return img, nil
}

func (s *AIGenerationService) generateGemini(ctx context.Context, prompt, modelName string, isPortrait bool, width, height int) (image.Image, error) {
	apiKey, err := s.settings.Get("google_api_key")
	if err != nil || apiKey == "" {
		return nil, fmt.Errorf("Google API key not configured")
	}

	aspectRatio := "4:3"
	if isPortrait {
		aspectRatio = "3:4"
	}

	imageConfig := map[string]interface{}{
		"aspectRatio": aspectRatio,
	}

	if geminiImageSizeModels[modelName] {
		maxDim := width
		if height > maxDim {
			maxDim = height
		}
		if maxDim > 2048 {
			imageConfig["imageSize"] = "4K"
		} else if maxDim > 1024 {
			imageConfig["imageSize"] = "2K"
		} else {
			imageConfig["imageSize"] = "1K"
		}
	}

	// It may choose a transparent background by itself. The other models refuse
	// the field.
	if modelName == "gemini-nano-banana-3" {
		imageConfig["background"] = "OPAQUE"
	}

	body := map[string]interface{}{
		"contents": []map[string]interface{}{
			{
				"parts": []map[string]interface{}{
					{"text": prompt},
				},
			},
		},
		"generationConfig": map[string]interface{}{
			"responseModalities": []string{"IMAGE"},
			"imageConfig":        imageConfig,
		},
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// Escaped: a client names the model, and the request carries the key
	endpoint := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent",
		url.PathEscape(modelName))

	client := &http.Client{Timeout: 120 * time.Second}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	// In a header, not ?key=: a failed request's error quotes the URL
	req.Header.Set("x-goog-api-key", apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Gemini API request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxAIReply))
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Gemini API error %d: %s", resp.StatusCode, apiErrorText(respBody))
	}

	var result struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					InlineData struct {
						Data     string `json:"data"`
						MimeType string `json:"mimeType"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	if len(result.Candidates) == 0 || len(result.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("no image data in Gemini response")
	}

	// The image is not necessarily the first part: text or thought parts
	// can come before it
	var b64Data string
	for _, part := range result.Candidates[0].Content.Parts {
		if part.InlineData.Data != "" {
			b64Data = part.InlineData.Data
			break
		}
	}
	if b64Data == "" {
		return nil, fmt.Errorf("no image data in Gemini response")
	}

	imgData, err := base64.StdEncoding.DecodeString(b64Data)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64 image: %w", err)
	}

	img, _, err := imageops.Decode(bytes.NewReader(imgData))
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}

	return img, nil
}
