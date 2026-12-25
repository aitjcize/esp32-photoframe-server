-- What a schedule makes with AI Generation; without a prompt, what the frame
-- is set to make.
ALTER TABLE device_schedule_bindings ADD COLUMN ai_provider TEXT NOT NULL DEFAULT '';
ALTER TABLE device_schedule_bindings ADD COLUMN ai_model TEXT NOT NULL DEFAULT '';
ALTER TABLE device_schedule_bindings ADD COLUMN ai_prompt TEXT NOT NULL DEFAULT '';
