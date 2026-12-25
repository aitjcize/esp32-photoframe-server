package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A device still set to a model the provider shut down gets the current
// default instead of a failing request.
func TestCurrentAIModel(t *testing.T) {
	assert.Equal(t, DefaultOpenAIModel, CurrentAIModel("openai", "gpt-image-1.5"))
	assert.Equal(t, DefaultOpenAIModel, CurrentAIModel("openai", "dall-e-3"))
	assert.Equal(t, DefaultOpenAIModel, CurrentAIModel("openai", ""))
	assert.Equal(t, DefaultGeminiModel, CurrentAIModel("google", "gemini-3.1-flash-image-preview"))
	assert.Equal(t, DefaultGeminiModel, CurrentAIModel("google", ""))
	// Current models are kept as chosen
	assert.Equal(t, "gpt-image-2.6-sunburst", CurrentAIModel("openai", "gpt-image-2.6-sunburst"))
	assert.Equal(t, "gemini-nano-banana-2.1", CurrentAIModel("google", "gemini-nano-banana-2.1"))
	assert.Equal(t, "gemini-3-pro-image", CurrentAIModel("google", "gemini-3-pro-image"))
}
