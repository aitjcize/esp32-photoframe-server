package service

// Firmware that names its schedules (rotate_schedules) reports
// X-Config-Format: 2. Each schedule holds its own source settings; the
// device-wide ones (LegacySourceKeys) and rotate_cron are ignored next to
// rotate_schedules, and refused from a server without it.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// ScheduleConfigFormat is the X-Config-Format of firmware with rotate_schedules.
const ScheduleConfigFormat = 2

// LegacySourceKeys maps each device-wide setting of older firmware to the
// schedule field that holds it now.
var LegacySourceKeys = map[string]string{
	"rotation_mode":          "source",
	"sd_rotation_mode":       "order",
	"image_url":              "url",
	"access_token":           "access_token",
	"http_header_key":        "http_header_key",
	"http_header_value":      "http_header_value",
	"save_downloaded_images": "save_downloaded_images",
}

// FrameSchedule is one entry of a frame's rotate_schedules. Fields holds
// every other field as given, so none the server doesn't know is lost.
type FrameSchedule struct {
	ID     string
	Cron   []string
	Fields map[string]json.RawMessage
}

func (s *FrameSchedule) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	if m == nil {
		return fmt.Errorf("schedule is not an object")
	}
	*s = FrameSchedule{Fields: map[string]json.RawMessage{}}
	if err := json.Unmarshal(m["id"], &s.ID); m["id"] != nil && err != nil {
		return err
	}
	if err := json.Unmarshal(m["cron"], &s.Cron); m["cron"] != nil && err != nil {
		return err
	}
	for k, v := range m {
		if k != "id" && k != "cron" {
			s.Fields[k] = v
		}
	}
	return nil
}

func (s FrameSchedule) MarshalJSON() ([]byte, error) {
	m := make(map[string]interface{}, len(s.Fields)+2)
	for k, v := range s.Fields {
		m[k] = v
	}
	m["id"] = s.ID
	cron := s.Cron
	if cron == nil {
		cron = []string{}
	}
	m["cron"] = cron
	return json.Marshal(m)
}

// clone copies s, its Fields too, without its rules.
func (s FrameSchedule) clone() FrameSchedule {
	out := FrameSchedule{ID: s.ID, Fields: make(map[string]json.RawMessage, len(s.Fields))}
	for k, v := range s.Fields {
		out.Fields[k] = v
	}
	return out
}

// HasSchedules reports whether a stored frame config holds rotate_schedules.
func HasSchedules(configRaw string) bool {
	var cfg map[string]json.RawMessage
	if json.Unmarshal([]byte(configRaw), &cfg) != nil {
		return false
	}
	_, ok := schedulesOf(cfg)
	return ok
}

func schedulesOf(cfg map[string]json.RawMessage) ([]FrameSchedule, bool) {
	raw, ok := cfg["rotate_schedules"]
	if !ok {
		return nil, false
	}
	var s []FrameSchedule
	if json.Unmarshal(raw, &s) != nil || s == nil {
		return nil, false
	}
	return s, true
}

// Channel changes require an explicit request to the frame's OTA endpoint.
func IsChannelKey(key string) bool {
	switch strings.ToLower(key) {
	case "channel", "ota_channel", "dev_channel":
		return true
	}
	return false
}

// ConfigForFrame is what may be sent of a stored config: next to
// rotate_schedules, rotate_cron as their rules (firmware without schedules,
// as after an OTA rollback, still runs them), no rotate_interval and none of
// the legacy device-wide source settings.
func ConfigForFrame(cfg map[string]interface{}) map[string]interface{} {
	if cfg == nil {
		return nil
	}
	list, scheduled := cfg["rotate_schedules"].([]interface{})
	out := make(map[string]interface{}, len(cfg))
	for k, v := range cfg {
		_, legacy := LegacySourceKeys[k]
		if !IsChannelKey(k) && !IsWakeSetting(k) && (!scheduled || (!legacy && k != "rotate_cron" && k != "rotate_interval")) {
			out[k] = v
		}
	}
	if !scheduled {
		return out
	}
	var schedules []FrameSchedule
	if raw, err := json.Marshal(list); err == nil && json.Unmarshal(raw, &schedules) == nil {
		out["rotate_cron"] = flatten(schedules)
	}
	return out
}

// WithoutSchedule drops the schedule and the legacy source settings in every
// form, for a frame that refuses them without rotate_schedules: the rest of
// the config still applies.
func WithoutSchedule(cfg map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(cfg))
	for k, v := range cfg {
		_, legacy := LegacySourceKeys[k]
		if !IsChannelKey(k) && !IsWakeSetting(k) && !legacy && k != "rotate_cron" && k != "rotate_interval" && k != "rotate_schedules" {
			out[k] = v
		}
	}
	return out
}

// FillScheduleFields gives each schedule of an edit that the stored config
// also has (by id) the stored value of every field the edit leaves out, as
// the frame keeps them.
func FillScheduleFields(edit map[string]interface{}, storedRaw string) {
	list, ok := edit["rotate_schedules"].([]interface{})
	if !ok {
		return
	}
	var stored struct {
		Schedules []map[string]interface{} `json:"rotate_schedules"`
	}
	if json.Unmarshal([]byte(storedRaw), &stored) != nil {
		return
	}
	byID := map[string]map[string]interface{}{}
	for _, s := range stored.Schedules {
		if id, _ := s["id"].(string); id != "" {
			byID[id] = s
		}
	}
	for _, item := range list {
		s, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		id, _ := s["id"].(string)
		for k, v := range byID[id] {
			if _, has := s[k]; !has {
				s[k] = v
			}
		}
	}
}

// legacyRules is a config's schedule in the older forms, or nil.
func legacyRules(cfg map[string]json.RawMessage) []string {
	var rules []string
	if json.Unmarshal(cfg["rotate_cron"], &rules) == nil && len(rules) > 0 {
		for i := range rules {
			rules[i] = normalizeRule(rules[i])
		}
		return rules
	}
	var seconds float64
	if json.Unmarshal(cfg["rotate_interval"], &seconds) == nil && seconds > 0 {
		return []string{intervalToCron(int(seconds))}
	}
	return nil
}

// intervalToCron mirrors the firmware's mapping of a legacy interval.
func intervalToCron(seconds int) string {
	switch {
	case seconds >= 3600 && seconds%3600 == 0:
		hours := seconds / 3600
		if hours <= 1 {
			return "0 * *"
		}
		if hours >= 24 {
			return "0 0 *"
		}
		return fmt.Sprintf("0 */%d *", hours)
	case seconds >= 60 && 3600%seconds == 0:
		return fmt.Sprintf("*/%d * *", seconds/60)
	}
	return "0 * *"
}

// NewScheduleID is a fresh schedule id: 8 lowercase hex digits.
func NewScheduleID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// SchedulesFromRules turns an edit made as plain rules into schedules, as
// the firmware does with rotate_cron alone (schedules_carry_rules): in the
// frame's order, each rule goes to the first schedule that had it unused,
// the other rules to the original first schedule, and a schedule left
// without rules goes.
func SchedulesFromRules(rules []string, frame []FrameSchedule, newID func() string) []FrameSchedule {
	if len(frame) == 0 {
		return []FrameSchedule{{ID: newID(), Cron: append([]string(nil), rules...), Fields: map[string]json.RawMessage{}}}
	}
	out := make([]FrameSchedule, len(frame))
	used := make([][]bool, len(frame))
	for i := range frame {
		out[i] = frame[i].clone()
		used[i] = make([]bool, len(frame[i].Cron))
	}
	var unmatched []string
	for _, r := range rules {
		r = normalizeRule(r)
		placed := false
		for i := 0; i < len(frame) && !placed; i++ {
			for k, c := range frame[i].Cron {
				if !used[i][k] && normalizeRule(c) == r {
					used[i][k] = true
					out[i].Cron = append(out[i].Cron, r)
					placed = true
					break
				}
			}
		}
		if !placed {
			unmatched = append(unmatched, r)
		}
	}
	// An edited rule of the first schedule stays with its settings
	out[0].Cron = append(out[0].Cron, unmatched...)
	kept := out[:0]
	for _, s := range out {
		if len(s.Cron) > 0 {
			kept = append(kept, s)
		}
	}
	return kept
}

func flatten(s []FrameSchedule) []string {
	out := []string{}
	for _, x := range s {
		out = append(out, x.Cron...)
	}
	return out
}

// ScheduleOnto is the frame's config with the stored config's schedule
// settings in place of its own: rotate_schedules, or in the older form the
// rules and device-wide source settings (for MigrateConfig to move over).
func ScheduleOnto(storedRaw, frameRaw string) (string, error) {
	var stored, frame map[string]json.RawMessage
	if err := json.Unmarshal([]byte(storedRaw), &stored); err != nil {
		return "", err
	}
	if err := json.Unmarshal([]byte(frameRaw), &frame); err != nil {
		return "", err
	}
	isSchedule := func(k string) bool {
		_, legacy := LegacySourceKeys[k]
		return legacy || k == "rotate_schedules" || k == "rotate_cron" || k == "rotate_interval"
	}
	out := map[string]json.RawMessage{}
	for k, v := range frame {
		if !isSchedule(k) {
			out[k] = v
		}
	}
	for k, v := range stored {
		if isSchedule(k) {
			out[k] = v
		}
	}
	raw, err := json.Marshal(out)
	return string(raw), err
}

// MigrateConfig moves a stored config in the older form onto the frame's
// rotate_schedules: the frame's schedules, or, when the stored config edits
// the rules, those rules as schedules; the stored device-wide source
// settings go into every schedule, as the firmware does with them. The rest
// of the stored config stays. It returns the stored config unchanged when
// the frame has no schedules.
func MigrateConfig(storedRaw, frameRaw string, newID func() string) (string, error) {
	var stored, frame map[string]json.RawMessage
	if err := json.Unmarshal([]byte(storedRaw), &stored); err != nil || stored == nil {
		stored = map[string]json.RawMessage{}
	}
	if err := json.Unmarshal([]byte(frameRaw), &frame); err != nil {
		return "", err
	}
	schedules, ok := schedulesOf(frame)
	if !ok {
		return storedRaw, nil
	}
	if rules := legacyRules(stored); rules != nil && !sameRules(rules, flatten(schedules)) {
		schedules = SchedulesFromRules(rules, schedules, newID)
	}
	var imageURL string
	_ = json.Unmarshal(stored["image_url"], &imageURL)
	for i := range schedules {
		if schedules[i].Fields == nil {
			schedules[i].Fields = map[string]json.RawMessage{}
		}
		for legacy, field := range LegacySourceKeys {
			if v, ok := stored[legacy]; ok {
				schedules[i].Fields[field] = v
			}
		}
		// The server that set the URL may keep sending settings
		if imageURL != "" {
			schedules[i].Fields["manage_config"] = json.RawMessage("true")
		}
	}
	for legacy := range LegacySourceKeys {
		delete(stored, legacy)
	}
	delete(stored, "rotate_cron")
	delete(stored, "rotate_interval")
	raw, err := json.Marshal(schedules)
	if err != nil {
		return "", err
	}
	stored["rotate_schedules"] = raw
	out, err := json.Marshal(stored)
	return string(out), err
}

// normalizeRule separates a rule's fields by single spaces, so rules compare
// by text (the firmware's schedule_rule_normalize)
func normalizeRule(r string) string {
	return strings.Join(strings.Fields(r), " ")
}

func sameRules(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if normalizeRule(a[i]) != normalizeRule(b[i]) {
			return false
		}
	}
	return true
}

// ScheduleChanges is what rotate_schedules has to carry for a frame that
// reported frameRaw: every schedule, in order, with its id and rules but only
// the fields that differ from the frame's (a token it has isn't sent again).
// changed is false when the frame's schedules already are these. Unless
// exact (frameRaw is known to be the frame's current config), all of them go.
func ScheduleChanges(schedules []interface{}, frameRaw string, exact bool) (out []interface{}, changed bool) {
	var frame struct {
		Schedules []map[string]interface{} `json:"rotate_schedules"`
	}
	if !exact || json.Unmarshal([]byte(frameRaw), &frame) != nil || frame.Schedules == nil {
		return schedules, true
	}
	byID := map[string]map[string]interface{}{}
	for _, f := range frame.Schedules {
		if id, _ := f["id"].(string); id != "" {
			byID[id] = f
		}
	}
	changed = len(schedules) != len(frame.Schedules)
	for i, item := range schedules {
		s, ok := item.(map[string]interface{})
		if !ok {
			return schedules, true
		}
		id, _ := s["id"].(string)
		f := byID[id]
		if f == nil || i >= len(frame.Schedules) || frame.Schedules[i]["id"] != id {
			changed = true
		}
		entry := map[string]interface{}{"id": s["id"], "cron": s["cron"]}
		for k, v := range s {
			if k == "id" || k == "cron" {
				continue
			}
			if fv, has := f[k]; f == nil || !has || !reflect.DeepEqual(fv, v) {
				entry[k] = v
				changed = true
			}
		}
		if f == nil || !reflect.DeepEqual(f["cron"], s["cron"]) {
			changed = true
		}
		out = append(out, entry)
	}
	return out, changed
}
