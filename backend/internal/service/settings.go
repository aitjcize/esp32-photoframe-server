package service

import (
	"os"
	"sync"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/btwake"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/googlephotos"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant"
	"gorm.io/gorm"
)

// CalendarConfigProvider wraps SettingsService to provide calendar-specific OAuth config.
// It implements googlephotos.ConfigProvider so we can create a separate OAuth client for calendar.
type CalendarConfigProvider struct {
	settings *SettingsService
}

func NewCalendarConfigProvider(s *SettingsService) *CalendarConfigProvider {
	return &CalendarConfigProvider{settings: s}
}

func (p *CalendarConfigProvider) GetGoogleConfig() (googlephotos.Config, error) {
	return p.settings.GetGoogleCalendarConfig()
}

type SettingsService struct {
	db        *gorm.DB
	mu        sync.Mutex
	callbacks []func(key, value string)
}

func NewSettingsService(db *gorm.DB) *SettingsService {
	return &SettingsService{db: db}
}

func (s *SettingsService) Get(key string) (string, error) {
	var setting model.Setting
	result := s.db.First(&setting, "key = ?", key)
	if result.Error != nil {
		return "", result.Error
	}
	return setting.Value, nil
}

func (s *SettingsService) Set(key string, value string) error {
	setting := model.Setting{Key: key, Value: value}
	// Save will create or update
	if err := s.db.Save(&setting).Error; err != nil {
		return err
	}
	s.notifyChanged(key, value)
	return nil
}

func (s *SettingsService) RegisterOnChange(callback func(key, value string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.callbacks = append(s.callbacks, callback)
}

func (s *SettingsService) notifyChanged(key, value string) {
	s.mu.Lock()
	callbacks := append([]func(key, value string){}, s.callbacks...)
	s.mu.Unlock()

	for _, callback := range callbacks {
		callback(key, value)
	}
}

func (s *SettingsService) GetAll() (map[string]string, error) {
	var settings []model.Setting
	result := s.db.Find(&settings)
	if result.Error != nil {
		return nil, result.Error
	}

	settingsMap := make(map[string]string)
	for _, setting := range settings {
		settingsMap[setting.Key] = setting.Value
	}
	return settingsMap, nil
}

// HomeAssistant returns the Home Assistant to wake frames through and to show
// things from, or nil.
// As its app, the server is given access to it; elsewhere it is a setting.
func (s *SettingsService) HomeAssistant() *btwake.HomeAssistant {
	if token := os.Getenv("SUPERVISOR_TOKEN"); token != "" {
		return &btwake.HomeAssistant{URL: "http://supervisor/core", Token: token}
	}
	url, _ := s.Get("home_assistant_url")
	token, _ := s.Get("home_assistant_token")
	if url == "" || token == "" {
		return nil
	}
	return &btwake.HomeAssistant{URL: url, Token: token}
}

// HomeAssistantClient reads from that Home Assistant; nil without one.
func (s *SettingsService) HomeAssistantClient() *homeassistant.Client {
	ha := s.HomeAssistant()
	if ha == nil {
		return nil
	}
	return &homeassistant.Client{URL: ha.URL, Token: ha.Token}
}

func (s *SettingsService) GetGoogleConfig() (googlephotos.Config, error) {
	clientID, _ := s.Get("google_client_id")
	clientSecret, _ := s.Get("google_client_secret")

	return googlephotos.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  "", // Will be set dynamically
		Scopes: []string{
			"https://www.googleapis.com/auth/photospicker.mediaitems.readonly",
			"https://www.googleapis.com/auth/userinfo.email",
			"https://www.googleapis.com/auth/userinfo.profile",
		},
	}, nil
}

func (s *SettingsService) GetGoogleCalendarConfig() (googlephotos.Config, error) {
	clientID, _ := s.Get("google_client_id")
	clientSecret, _ := s.Get("google_client_secret")

	return googlephotos.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  "", // Will be set dynamically
		Scopes: []string{
			"https://www.googleapis.com/auth/calendar.readonly",
			"https://www.googleapis.com/auth/userinfo.email",
			"https://www.googleapis.com/auth/userinfo.profile",
		},
	}, nil
}
