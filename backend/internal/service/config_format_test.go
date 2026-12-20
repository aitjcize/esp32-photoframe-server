package service

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func counterIDs() func() string {
	n := 0
	return func() string {
		n++
		return fmt.Sprintf("0000000%d", n)
	}
}

// sched builds a FrameSchedule from its JSON.
func sched(t *testing.T, raw string) FrameSchedule {
	t.Helper()
	var s FrameSchedule
	require.NoError(t, json.Unmarshal([]byte(raw), &s))
	return s
}

func schedJSON(t *testing.T, s []FrameSchedule) string {
	t.Helper()
	raw, err := json.Marshal(s)
	require.NoError(t, err)
	return string(raw)
}

func TestFrameScheduleKeepsEveryField(t *testing.T) {
	raw := `{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url","url":"http://ha/x",` +
		`"access_token":"tok","manage_config":true,"future":{"x":1}}`
	s := sched(t, raw)
	assert.Equal(t, "aaaaaaaa", s.ID)
	assert.Equal(t, []string{"0 8 *"}, s.Cron)
	back, err := json.Marshal(s)
	require.NoError(t, err)
	assert.JSONEq(t, raw, string(back))
	assert.Error(t, json.Unmarshal([]byte(`"x"`), &s))
}

func TestSchedulesFromRules(t *testing.T) {
	frame := []FrameSchedule{
		sched(t, `{"id":"aaaaaaaa","cron":["0 8 1-5","30 12 1-5"],"source":"url","url":"http://ha/x","access_token":"t"}`),
		sched(t, `{"id":"bbbbbbbb","cron":["0 */6 *"],"source":"storage"}`),
		sched(t, `{"id":"cccccccc","cron":["0 */6 *"],"source":"url"}`),
	}
	got := SchedulesFromRules(
		[]string{"0 8 1-5", "0 */6 *", "0 */6 *", "0 */6 *", "15 9 *", "30 12 1-5"},
		frame, counterIDs())
	assert.JSONEq(t, `[
		{"id":"aaaaaaaa","cron":["0 8 1-5","30 12 1-5","0 */6 *","15 9 *"],"source":"url","url":"http://ha/x","access_token":"t"},
		{"id":"bbbbbbbb","cron":["0 */6 *"],"source":"storage"},
		{"id":"cccccccc","cron":["0 */6 *"],"source":"url"}
	]`, schedJSON(t, got), "its rules that are left, each schedule once; new rules join the first")

	// Rules match by their fields, however spaced (schedule_rule_normalize)
	got = SchedulesFromRules([]string{" 0  8\t1-5", "0 */6  *"}, frame, counterIDs())
	assert.JSONEq(t, `[
		{"id":"aaaaaaaa","cron":["0 8 1-5"],"source":"url","url":"http://ha/x","access_token":"t"},
		{"id":"bbbbbbbb","cron":["0 */6 *"],"source":"storage"}
	]`, schedJSON(t, got))

	// A schedule loses the rules no longer there, and goes without any.
	got = SchedulesFromRules([]string{"0 */6 *"}, frame, counterIDs())
	assert.JSONEq(t, `[{"id":"bbbbbbbb","cron":["0 */6 *"],"source":"storage"}]`, schedJSON(t, got))

	// Nothing kept: every rule in the frame's first schedule.
	got = SchedulesFromRules([]string{"15 9 *", "0 20 *"}, frame, counterIDs())
	assert.JSONEq(t, `[{"id":"aaaaaaaa","cron":["15 9 *","0 20 *"],"source":"url","url":"http://ha/x","access_token":"t"}]`,
		schedJSON(t, got))
	got = SchedulesFromRules([]string{"15 9 *"}, nil, counterIDs())
	assert.JSONEq(t, `[{"id":"00000001","cron":["15 9 *"]}]`, schedJSON(t, got))

	// The firmware's Schedules.CarryRulesByText, case for case
	abc := []FrameSchedule{sched(t, `{"id":"a","cron":["0 7 *","0 8 *"]}`),
		sched(t, `{"id":"b","cron":["0 12 *"],"source":"url"}`), sched(t, `{"id":"c","cron":["0 20 *"]}`)}
	got = SchedulesFromRules([]string{"0 12 *", "0 7 *", "0 21 *"}, abc, counterIDs())
	assert.JSONEq(t, `[{"id":"a","cron":["0 7 *","0 21 *"]},{"id":"b","cron":["0 12 *"],"source":"url"}]`,
		schedJSON(t, got))
	ab := []FrameSchedule{sched(t, `{"id":"a","cron":["0 7 *"]}`), sched(t, `{"id":"b","cron":["0 7 *"]}`)}
	got = SchedulesFromRules([]string{"0 7 *", "0 7 *", "0 7 *"}, ab, counterIDs())
	assert.JSONEq(t, `[{"id":"a","cron":["0 7 *","0 7 *"]},{"id":"b","cron":["0 7 *"]}]`, schedJSON(t, got))
	got = SchedulesFromRules([]string{"0 9 *"}, got, counterIDs())
	assert.JSONEq(t, `[{"id":"a","cron":["0 9 *"]}]`, schedJSON(t, got))

	// The frame's schedules are left alone.
	assert.Equal(t, []string{"0 8 1-5", "30 12 1-5"}, frame[0].Cron)
}

func TestMigrateConfig(t *testing.T) {
	frame := `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url","url":"http://a/image",` +
		`"access_token":"ta","manage_config":false,"future":1},` +
		`{"id":"bbbbbbbb","cron":["0 */6 *"],"source":"storage","order":"sequential"}],` +
		`"rotate_cron":["0 8 *","0 */6 *"],"rotation_mode":"url","image_url":"http://a/image","timezone":"UTC0"}`
	migrate := func(stored string) (map[string]json.RawMessage, string) {
		out, err := MigrateConfig(stored, frame, counterIDs())
		require.NoError(t, err)
		var cfg map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(out), &cfg))
		for _, k := range []string{"rotate_cron", "rotate_interval", "rotation_mode", "sd_rotation_mode",
			"image_url", "access_token", "http_header_key", "http_header_value", "save_downloaded_images"} {
			assert.NotContains(t, cfg, k)
		}
		s, ok := schedulesOf(cfg)
		require.True(t, ok)
		return cfg, schedJSON(t, s)
	}

	// The same rules and no source settings: the frame's schedules as they
	// are; the rest of the edit stays.
	cfg, s := migrate(`{"rotate_cron":["0 8 *","0 */6 *"],"timezone":"CET"}`)
	assert.JSONEq(t, `[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url","url":"http://a/image","access_token":"ta","manage_config":false,"future":1},
		{"id":"bbbbbbbb","cron":["0 */6 *"],"source":"storage","order":"sequential"}]`, s)
	assert.JSONEq(t, `"CET"`, string(cfg["timezone"]))

	// The device-wide settings go into every schedule; a server that set the
	// URL keeps managing the frame.
	_, s = migrate(`{"rotate_cron":["0 8 *","0 */6 *"],"rotation_mode":"url","sd_rotation_mode":"random",` +
		`"image_url":"http://server:9607/image","access_token":"tok","http_header_key":"K",` +
		`"http_header_value":"V","save_downloaded_images":false}`)
	each := `"source":"url","order":"random","url":"http://server:9607/image","access_token":"tok",` +
		`"http_header_key":"K","http_header_value":"V","save_downloaded_images":false,"manage_config":true`
	assert.JSONEq(t, `[{"id":"aaaaaaaa","cron":["0 8 *"],`+each+`,"future":1},{"id":"bbbbbbbb","cron":["0 */6 *"],`+each+`}]`, s)

	// Without an image URL, manage_config stays the frame's.
	_, s = migrate(`{"rotation_mode":"storage","image_url":""}`)
	assert.JSONEq(t, `[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"storage","url":"","access_token":"ta","manage_config":false,"future":1},
		{"id":"bbbbbbbb","cron":["0 */6 *"],"source":"storage","order":"sequential","url":""}]`, s)

	// Edited rules are matched by text; a new one joins the first schedule,
	// though it lost its own rules.
	_, s = migrate(`{"rotate_cron":["0 */6 *","15 9 *"]}`)
	assert.JSONEq(t, `[{"id":"aaaaaaaa","cron":["15 9 *"],"source":"url","url":"http://a/image","access_token":"ta","manage_config":false,"future":1},
		{"id":"bbbbbbbb","cron":["0 */6 *"],"source":"storage","order":"sequential"}]`, s)

	// A legacy interval is a rule too: one schedule holding it.
	_, s = migrate(`{"rotate_interval":7200}`)
	assert.JSONEq(t, `[{"id":"aaaaaaaa","cron":["0 */2 *"],"source":"url","url":"http://a/image","access_token":"ta","manage_config":false,"future":1}]`, s)

	// A frame without schedules changes nothing.
	out, err := MigrateConfig(`{"rotate_cron":["0 8 *"]}`, `{"rotate_cron":["0 8 *"]}`, counterIDs())
	require.NoError(t, err)
	assert.Equal(t, `{"rotate_cron":["0 8 *"]}`, out)
}

func TestFillScheduleFields(t *testing.T) {
	stored := `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url","url":"http://x",` +
		`"access_token":"secret","http_header_key":"K","future":1}]}`
	edit := map[string]interface{}{"rotate_schedules": []interface{}{
		map[string]interface{}{"id": "aaaaaaaa", "cron": []interface{}{"0 9 *"}, "access_token": ""},
		map[string]interface{}{"id": "bbbbbbbb", "cron": []interface{}{"0 10 *"}},
	}}
	FillScheduleFields(edit, stored)
	raw, err := json.Marshal(edit)
	require.NoError(t, err)
	assert.JSONEq(t, `{"rotate_schedules":[
		{"id":"aaaaaaaa","cron":["0 9 *"],"source":"url","url":"http://x","access_token":"","http_header_key":"K","future":1},
		{"id":"bbbbbbbb","cron":["0 10 *"]}]}`, string(raw), "what the edit sets wins; the rest is the stored value")

	// No schedules in the edit, or none stored: nothing to fill.
	legacy := map[string]interface{}{"rotate_cron": []interface{}{"0 8 *"}}
	FillScheduleFields(legacy, stored)
	assert.Equal(t, map[string]interface{}{"rotate_cron": []interface{}{"0 8 *"}}, legacy)
	FillScheduleFields(edit, `nope`)
}

func TestConfigForFrame(t *testing.T) {
	withSchedules := map[string]interface{}{
		"rotate_schedules": []interface{}{
			map[string]interface{}{"id": "aaaaaaaa", "cron": []interface{}{"0 8 *", "30 12 *"}},
			map[string]interface{}{"id": "bbbbbbbb", "cron": []interface{}{"0 */6 *"}},
		},
		"rotate_cron":     []interface{}{"stale"},
		"rotate_interval": 3600.0,
		"timezone":        "UTC0",
	}
	// The device-wide source settings the frame reports never go back
	for k := range LegacySourceKeys {
		withSchedules[k] = "x"
	}
	assert.Equal(t, map[string]interface{}{
		"rotate_schedules": withSchedules["rotate_schedules"],
		"rotate_cron":      []string{"0 8 *", "30 12 *", "0 */6 *"},
		"timezone":         "UTC0",
	}, ConfigForFrame(withSchedules))
	assert.Contains(t, withSchedules, "rotate_cron", "the stored copy is left alone")

	legacy := map[string]interface{}{"rotate_cron": []interface{}{"0 * *"}, "image_url": "http://x", "timezone": "UTC0"}
	assert.Equal(t, legacy, ConfigForFrame(legacy))
	assert.Equal(t, map[string]interface{}{"timezone": "UTC0"}, WithoutSchedule(withSchedules))

	assert.True(t, HasSchedules(`{"rotate_schedules":[]}`))
	for _, raw := range []string{`{}`, `{"rotate_schedules":null}`, `{"rotate_schedules":"x"}`, `nope`} {
		assert.False(t, HasSchedules(raw), raw)
	}
	assert.Regexp(t, `^[0-9a-f]{8}$`, NewScheduleID())
}

func TestScheduleChanges(t *testing.T) {
	frame := `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"url":"u","n":1},{"id":"bbbbbbbb","cron":["0 9 *"]}]}`
	list := func(raw string) []interface{} {
		var v []interface{}
		require.NoError(t, json.Unmarshal([]byte(raw), &v))
		return v
	}
	same := list(`[{"id":"aaaaaaaa","cron":["0 8 *"],"url":"u","n":1},{"id":"bbbbbbbb","cron":["0 9 *"]}]`)
	_, changed := ScheduleChanges(same, frame, true)
	assert.False(t, changed)

	// Reordered: the list goes, each entry with no more than its id and rules
	out, changed := ScheduleChanges(list(`[{"id":"bbbbbbbb","cron":["0 9 *"]},{"id":"aaaaaaaa","cron":["0 8 *"],"url":"u","n":1}]`), frame, true)
	assert.True(t, changed)
	raw, _ := json.Marshal(out)
	assert.JSONEq(t, `[{"id":"bbbbbbbb","cron":["0 9 *"]},{"id":"aaaaaaaa","cron":["0 8 *"]}]`, string(raw))

	// A changed number, a new schedule; an unknown frame gets everything
	out, _ = ScheduleChanges(list(`[{"id":"aaaaaaaa","cron":["0 8 *"],"url":"u","n":2},{"id":"cccccccc","cron":["0 1 *"],"x":true}]`), frame, true)
	raw, _ = json.Marshal(out)
	assert.JSONEq(t, `[{"id":"aaaaaaaa","cron":["0 8 *"],"n":2},{"id":"cccccccc","cron":["0 1 *"],"x":true}]`, string(raw))
	// A snapshot not known to be current proves nothing: everything goes
	withToken := list(`[{"id":"aaaaaaaa","cron":["0 8 *"],"url":"u","n":1,"access_token":"t"}]`)
	stale := `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"url":"u","n":1,"access_token":"t"}]}`
	out, changed = ScheduleChanges(withToken, stale, false)
	assert.True(t, changed)
	assert.Equal(t, withToken, out)
	out, changed = ScheduleChanges(same, "", true)
	assert.True(t, changed)
	assert.Equal(t, same, out)
}

// ScheduleOnto keeps the frame's settings and takes the stored schedule
// settings, in either form.
func TestScheduleOnto(t *testing.T) {
	frame := `{"rotate_schedules":[{"id":"aaaaaaaa"}],"rotate_cron":["0 8 *"],"timezone":"UTC0"}`
	got, err := ScheduleOnto(`{"rotate_schedules":[{"id":"cccccccc"}],"timezone":"CET"}`, frame)
	require.NoError(t, err)
	assert.JSONEq(t, `{"rotate_schedules":[{"id":"cccccccc"}],"timezone":"UTC0"}`, got)

	got, err = ScheduleOnto(`{"rotate_cron":["0 9 *"],"image_url":"http://s/image","timezone":"CET"}`, frame)
	require.NoError(t, err)
	assert.JSONEq(t, `{"rotate_cron":["0 9 *"],"image_url":"http://s/image","timezone":"UTC0"}`, got)
}
