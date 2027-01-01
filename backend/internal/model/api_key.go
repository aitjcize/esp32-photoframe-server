package model

import "time"

// ScopeAgent is the scope of an AI agent's key: it makes pages and widgets, and
// puts pages on frames.
const ScopeAgent = "agent"

type APIKey struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	UserID    uint      `gorm:"index:idx_api_keys_user_id;index:idx_api_keys_user_device,priority:1" json:"user_id"`
	DeviceID  *uint     `gorm:"index:idx_api_keys_user_device,priority:2" json:"device_id"`
	Name      string    `json:"name"`
	Scope     string    `gorm:"default:''" json:"scope"` // "" for a frame's
	CreatedAt time.Time `json:"created_at"`
}
