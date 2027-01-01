package model

import "time"

// ScopePages is the scope of a key to build pages with, as for an AI agent.
const ScopePages = "pages"

// ScopeFrames is ScopePages, and to put pages on frames: which page a schedule
// shows, and what of the home is on it.
const ScopeFrames = "frames"

// ScopeWidgets is the scope of a key to try widgets and to add those called
// local/, for an AI agent that makes them.
const ScopeWidgets = "widgets"

type APIKey struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	UserID    uint      `gorm:"index:idx_api_keys_user_id;index:idx_api_keys_user_device,priority:1" json:"user_id"`
	DeviceID  *uint     `gorm:"index:idx_api_keys_user_device,priority:2" json:"device_id"`
	Name      string    `json:"name"`
	Scope     string    `gorm:"default:''" json:"scope"` // "" for a frame's
	CreatedAt time.Time `json:"created_at"`
}
