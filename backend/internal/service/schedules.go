package service

// A frame's schedules (rotate_schedules on the frame, each with a stable id)
// can each draw from their own photo source. The frame names the schedule in
// force with X-Rotation-Schedule; a schedule with no binding, or a request
// without the header, uses the frame's own settings.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// ApplyScheduleBinding points device at the binding of scheduleID, if there
// is one, for this request only. It reports whether it did.
func ApplyScheduleBinding(db *gorm.DB, device *model.Device, scheduleID string) bool {
	if device == nil || !model.ValidScheduleID(scheduleID) {
		return false
	}
	var b model.DeviceScheduleBinding
	if err := db.Where("device_id = ? AND schedule_id = ?", device.ID, scheduleID).
		Take(&b).Error; err != nil {
		return false
	}
	device.Source = b.Source
	device.PageID = b.PageID
	device.ImageConnectionID = b.ImageConnectionID
	device.RotationOrder = b.RotationOrder
	device.ScheduleID = scheduleID
	if b.Collage != nil {
		device.EnableCollage = *b.Collage
	}
	if b.AIPrompt != "" {
		device.AIProvider, device.AIModel, device.AIPrompt = b.AIProvider, b.AIModel, b.AIPrompt
	}
	if len(b.ImageURLs) > 0 {
		device.ImageURLs = b.ImageURLs
	}
	return true
}

// ScheduleBindingsFor returns each device's bindings, keyed by device id.
func ScheduleBindingsFor(db *gorm.DB, deviceIDs []uint) (map[uint][]model.DeviceScheduleBinding, error) {
	out := map[uint][]model.DeviceScheduleBinding{}
	if len(deviceIDs) == 0 {
		return out, nil
	}
	var rows []model.DeviceScheduleBinding
	if err := db.Where("device_id IN ?", deviceIDs).Order("device_id, schedule_id").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, b := range rows {
		out[b.DeviceID] = append(out[b.DeviceID], b)
	}
	return out, nil
}

// ErrInvalidBinding is a binding a client may not store (a 400).
var ErrInvalidBinding = errors.New("invalid schedule binding")

// ScheduleAI is what AI Generation makes for a schedule. Without a prompt it
// makes what the frame is set to.
type ScheduleAI struct {
	Provider, Model, Prompt string
}

func (ai ScheduleAI) checked() (ScheduleAI, error) {
	ai.Prompt = strings.TrimSpace(ai.Prompt)
	if ai.Prompt == "" {
		return ScheduleAI{}, nil
	}
	if ai.Provider != "openai" && ai.Provider != "google" {
		return ai, fmt.Errorf("%w: ai_provider must be openai or google", ErrInvalidBinding)
	}
	if ai.Model == "" {
		ai.Model = CurrentAIModel(ai.Provider, "")
	}
	return ai, nil
}

// SetScheduleBinding stores the binding of one schedule, or clears it when
// source is "" (the schedule then uses the frame's settings again). A nil
// collage, ai, urls or page keeps what the schedule has.
func SetScheduleBinding(db *gorm.DB, deviceID uint, scheduleID, source string, connID *uint, order string, collage *bool, ai *ScheduleAI, urls *[]string, page PageChoice) (*model.DeviceScheduleBinding, error) {
	if !model.ValidScheduleID(scheduleID) {
		return nil, fmt.Errorf("%w: schedule id must be 8 lowercase hex digits", ErrInvalidBinding)
	}
	if source == "" {
		return nil, clearScheduleBindings(db, deviceID, []string{scheduleID})
	}
	if !model.KnownImageSource(source) {
		return nil, fmt.Errorf("%w: unknown source %q", ErrInvalidBinding, source)
	}
	if order == "" {
		order = model.RotationRandom
	}
	if model.KnownRotationOrder(order) == "" {
		return nil, fmt.Errorf("%w: rotation_order must be random, oldest_first or newest_first", ErrInvalidBinding)
	}
	conn, err := ImageConnectionFor(db, source, connID)
	if err != nil {
		return nil, fmt.Errorf("%w: image_connection_id: %v", ErrInvalidBinding, err)
	}
	b := model.DeviceScheduleBinding{DeviceID: deviceID, ScheduleID: scheduleID, Source: source,
		ImageConnectionID: conn, RotationOrder: order, URL: storedScheduleURL(db, deviceID, scheduleID)}
	columns := []string{"source", "image_connection_id", "rotation_order", "url"}
	if collage != nil {
		b.Collage = collage
		columns = append(columns, "collage")
	}
	if ai != nil {
		own, err := ai.checked()
		if err != nil {
			return nil, err
		}
		b.AIProvider, b.AIModel, b.AIPrompt = own.Provider, own.Model, own.Prompt
		columns = append(columns, "ai_provider", "ai_model", "ai_prompt")
	}
	if urls != nil {
		own, err := model.CheckedURLs(*urls)
		if err != nil {
			return nil, fmt.Errorf("%w: image_urls: %v", ErrInvalidBinding, err)
		}
		b.ImageURLs = own
		columns = append(columns, "image_urls")
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		var existing int64
		if err := tx.Model(&model.DeviceScheduleBinding{}).
			Where("device_id = ? AND schedule_id = ?", deviceID, scheduleID).Count(&existing).Error; err != nil {
			return err
		}
		// An upsert, so an update keeps the schedule's album selections
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "device_id"}, {Name: "schedule_id"}},
			DoUpdates: clause.AssignmentColumns(columns),
		}).Create(&b).Error; err != nil {
			return err
		}
		// With what it kept
		if err := tx.Where("device_id = ? AND schedule_id = ?", deviceID, scheduleID).Take(&b).Error; err != nil {
			return err
		}
		id, err := setPage(tx, deviceID, scheduleID, b.Source, b.PageID, page)
		if err != nil {
			return err
		}
		if err := tx.Model(&b).Update("page_id", id).Error; err != nil {
			return err
		}
		b.PageID = id
		if existing > 0 {
			return nil
		}
		return seedFromFrameAlbums(tx, &b)
	})
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// seedFromFrameAlbums gives a new binding on the frame's own source the
// frame's album selection there. Until it had a binding the schedule was
// served that selection, so it stays restricted even if the albums the
// client sends next never arrive.
func seedFromFrameAlbums(tx *gorm.DB, b *model.DeviceScheduleBinding) error {
	var device model.Device
	if err := tx.Select("id", "source", "image_connection_id").First(&device, b.DeviceID).Error; err != nil {
		return err
	}
	// The frame on every connection covers the one the binding names
	within := device.ImageConnectionID == nil ||
		(b.ImageConnectionID != nil && *device.ImageConnectionID == *b.ImageConnectionID)
	if device.Source != b.Source || !within {
		return nil
	}
	q := tx.Model(&model.DeviceAlbumMapping{}).
		Joins("JOIN albums ON albums.id = device_album_mappings.album_id").
		Where("device_album_mappings.device_id = ? AND albums.source = ?", b.DeviceID, b.Source)
	if b.ImageConnectionID != nil {
		q = q.Where("albums.connection_id = ?", *b.ImageConnectionID)
	}
	var ids []uint
	if err := q.Pluck("device_album_mappings.album_id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		if err := tx.Create(&model.DeviceScheduleAlbumMapping{DeviceID: b.DeviceID,
			ScheduleID: b.ScheduleID, AlbumID: id}).Error; err != nil {
			return err
		}
	}
	return nil
}

// clearScheduleBindings drops bindings with their albums and rounds (the
// cascades too, in case foreign keys are off).
func clearScheduleBindings(db *gorm.DB, deviceID uint, scheduleIDs []string) error {
	if len(scheduleIDs) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		where := "device_id = ? AND schedule_id IN ?"
		if err := tx.Where(where, deviceID, scheduleIDs).Delete(&model.DeviceScheduleAlbumMapping{}).Error; err != nil {
			return err
		}
		if err := tx.Where(where, deviceID, scheduleIDs).Delete(&model.DeviceRoundImage{}).Error; err != nil {
			return err
		}
		if err := tx.Where(where, deviceID, scheduleIDs).Delete(&model.PageSetup{}).Error; err != nil {
			return err
		}
		return tx.Where(where, deviceID, scheduleIDs).Delete(&model.DeviceScheduleBinding{}).Error
	})
}

// PruneScheduleBindings drops the bindings of the schedules that are gone
// under configRaw, or on another URL than the one they were bound with. One
// set to storage keeps its binding, for when it returns to this server, at
// whatever address; a removal of what it refers to drops it
// (releaseRetained). A config without
// rotate_schedules (older firmware, or a partial one) prunes nothing. What
// alsoKeep would serve, such as the frame's config until an edit reaches it,
// keeps its binding too.
func PruneScheduleBindings(db *gorm.DB, deviceID uint, configRaw string, alsoKeep ...string) error {
	configs := []map[string]scheduleSource{}
	for i, raw := range append([]string{configRaw}, alsoKeep...) {
		s, ok := scheduleSources(raw)
		if !ok && i == 0 {
			return nil
		}
		configs = append(configs, s)
	}
	var bindings []model.DeviceScheduleBinding
	if err := db.Where("device_id = ?", deviceID).Find(&bindings).Error; err != nil {
		return err
	}
	var gone, stored []string
	for _, b := range bindings {
		bound, storage, url := false, false, b.URL
		for _, cfg := range configs {
			if s, ok := cfg[b.ScheduleID]; ok {
				if boundURL(b, s) {
					bound = true
					if url == "" {
						url = strings.TrimSpace(s.URL)
					}
				}
				storage = storage || s.Source != "url"
			}
		}
		if bound && url != b.URL {
			// Back from storage: it is of this address now
			if err := db.Model(&model.DeviceScheduleBinding{}).
				Where("device_id = ? AND schedule_id = ?", deviceID, b.ScheduleID).
				Update("url", url).Error; err != nil {
				return err
			}
		}
		if !bound && storage {
			stored = append(stored, b.ScheduleID)
		} else if !bound {
			gone = append(gone, b.ScheduleID)
		}
	}
	if len(stored) > 0 {
		if err := db.Model(&model.DeviceScheduleBinding{}).
			Where("device_id = ? AND schedule_id IN ?", deviceID, stored).Update("url", "").Error; err != nil {
			return err
		}
	}
	return clearScheduleBindings(db, deviceID, gone)
}

// boundURL reports whether a schedule at url still fetches what b was bound
// for: the URL it had then (any that may be ours for a binding without one).
func boundURL(b model.DeviceScheduleBinding, s scheduleSource) bool {
	if b.URL == "" {
		return s.mayFetchHere()
	}
	return s.Source == "url" && strings.TrimSpace(s.URL) == b.URL
}

type scheduleSource struct {
	Source      string `json:"source"`
	URL         string `json:"url"`
	AccessToken string `json:"access_token"`
	HeaderValue string `json:"http_header_value"`

	ManageConfig bool `json:"manage_config"`
}

// mayFetchHere reports whether the schedule may fetch from this server: a URL
// schedule at an image path (or blank, for firmware that used the frame's own
// URL) that sends a credential (header or ?token=), as this server knows a
// frame only by its token. Kept when unsure: dropping a source in use breaks
// the frame.
func (s scheduleSource) mayFetchHere() bool {
	if !s.atImagePath() {
		return false
	}
	raw := strings.TrimSpace(s.URL)
	if raw == "" || s.AccessToken != "" || s.HeaderValue != "" {
		return true
	}
	// The token may ride in the URL (middleware.extractToken)
	u, err := url.Parse(raw)
	return err == nil && u.Query().Get("token") != ""
}

// atImagePath reports whether a URL schedule's URL could be an image
// endpoint, or is blank.
func (s scheduleSource) atImagePath() bool {
	if s.Source != "url" {
		return false
	}
	raw := strings.TrimSpace(s.URL)
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Path == "/image" || strings.Contains(u.Path, "/image/") || strings.HasSuffix(u.Path, "/image"))
}

// scheduleSources are a config's schedules by id; false without
// rotate_schedules.
func scheduleSources(configRaw string) (map[string]scheduleSource, bool) {
	var cfg struct {
		Schedules *[]struct {
			ID string `json:"id"`
			scheduleSource
		} `json:"rotate_schedules"`
	}
	if json.Unmarshal([]byte(configRaw), &cfg) != nil || cfg.Schedules == nil {
		return nil, false
	}
	out := map[string]scheduleSource{}
	for _, s := range *cfg.Schedules {
		out[s.ID] = s.scheduleSource
	}
	return out, true
}

// ServerScheduleURLs are the URLs of a config's URL schedules at an image
// path that send a token ours accepts, as the access token or ?token=: proof
// they fetch from this server whatever host name they use.
func ServerScheduleURLs(configRaw string, ours func(token string) bool) []string {
	sources, _ := scheduleSources(configRaw)
	seen := map[string]bool{}
	out := []string{}
	for _, s := range sources {
		if raw := strings.TrimSpace(s.URL); !seen[raw] && s.fetchesHere(ours) {
			seen[raw] = true
			out = append(out, raw)
		}
	}
	sort.Strings(out)
	return out
}

// fetchesHere reports whether the schedule is at an image path with a token
// that ours accepts.
func (s scheduleSource) fetchesHere(ours func(token string) bool) bool {
	raw := strings.TrimSpace(s.URL)
	if raw == "" || !s.atImagePath() {
		return false
	}
	token := s.AccessToken
	if token == "" {
		if u, err := url.Parse(raw); err == nil {
			token = u.Query().Get("token")
		}
	}
	return token != "" && ours(token)
}

// PictureSchedule is a schedule of a frame's config.
type PictureSchedule struct {
	ID   string   // "" for the only one of firmware without rotate_schedules
	Cron []string // When it changes the picture
	Here bool     // Whether it fetches from this server
}

// PictureSchedules are a frame's schedules in their order, and whether it
// changes its picture by itself at all.
func PictureSchedules(db *gorm.DB, d model.Device, ours func(token string) bool) (out []PictureSchedule, rotates bool, err error) {
	var cfg struct {
		Rotates   *bool `json:"auto_rotate"`
		Schedules *[]struct {
			ID   string   `json:"id"`
			Cron []string `json:"cron"`
			scheduleSource
		} `json:"rotate_schedules"`
		Cron  []string `json:"rotate_cron"`
		Mode  string   `json:"rotation_mode"`
		URL   string   `json:"image_url"`
		Token string   `json:"access_token"`
	}
	if json.Unmarshal([]byte(d.DeviceConfig), &cfg) != nil {
		return nil, false, nil // Never heard from
	}
	rotates = cfg.Rotates == nil || *cfg.Rotates
	if cfg.Schedules == nil {
		old := scheduleSource{Source: cfg.Mode, URL: cfg.URL, AccessToken: cfg.Token}
		here := old.fetchesHere(ours) || d.Source != "" && strings.TrimSpace(old.URL) != "" && old.atImagePath()
		return []PictureSchedule{{Cron: cfg.Cron, Here: here}}, rotates, nil
	}
	bindings, err := ScheduleBindingsFor(db, []uint{d.ID})
	if err != nil {
		return nil, false, err
	}
	for _, s := range *cfg.Schedules {
		// One that is set up here may have a token of no frame in particular
		here := s.fetchesHere(ours) || slices.ContainsFunc(bindings[d.ID], func(b model.DeviceScheduleBinding) bool {
			return b.ScheduleID == s.ID && boundURL(b, s.scheduleSource)
		})
		out = append(out, PictureSchedule{s.ID, s.Cron, here})
	}
	return out, rotates, nil
}

// ScheduleURLs are the URLs of a config's schedules by id.
func ScheduleURLs(configRaw string) map[string]string {
	s, _ := scheduleSources(configRaw)
	out := make(map[string]string, len(s))
	for id, v := range s {
		out[id] = strings.TrimSpace(v.URL)
	}
	return out
}

// storedScheduleURL is the URL of a schedule in the device's stored config.
func storedScheduleURL(db *gorm.DB, deviceID uint, scheduleID string) string {
	var device model.Device
	if db.Select("device_config").First(&device, deviceID).Error != nil {
		return ""
	}
	s, _ := scheduleSources(device.DeviceConfig)
	return strings.TrimSpace(s[scheduleID].URL)
}

// PruneForFrameConfig is PruneScheduleBindings once the frame runs
// configRaw, and also drops the frame's own photo source when none of its
// schedules can fetch from this server any more.
func PruneForFrameConfig(db *gorm.DB, deviceID uint, configRaw string) error {
	if err := PruneScheduleBindings(db, deviceID, configRaw); err != nil {
		return err
	}
	if serving, ok := servingSchedules(configRaw); ok && len(serving) == 0 {
		return db.Model(&model.Device{}).Where("id = ?", deviceID).
			Updates(map[string]interface{}{"source": "", "image_connection_id": nil}).Error
	}
	return nil
}

// servingSchedules are the ids of a config's schedules that may fetch from
// this server; false without rotate_schedules.
func servingSchedules(configRaw string) (map[string]bool, bool) {
	sources, ok := scheduleSources(configRaw)
	if !ok {
		return nil, false
	}
	out := map[string]bool{}
	for id, s := range sources {
		if s.mayFetchHere() {
			out[id] = true
		}
	}
	return out, true
}
