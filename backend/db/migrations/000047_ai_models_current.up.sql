-- The AI image models the providers have shut down: devices set to one move
-- to the provider's current default (service.CurrentAIModel maps them at
-- generation time as well).
UPDATE devices SET ai_model = 'gpt-image-2.6-flare'
WHERE ai_provider = 'openai'
  AND ai_model IN ('dall-e-2', 'dall-e-3', 'gpt-image-1', 'gpt-image-1-mini', 'gpt-image-1.5', 'gpt-image-2');

UPDATE devices SET ai_model = 'gemini-nano-banana-2.1'
WHERE ai_provider = 'google'
  AND ai_model IN ('gemini-2.5-flash-image', 'gemini-3.1-flash-image-preview', 'gemini-3-pro-image-preview');
