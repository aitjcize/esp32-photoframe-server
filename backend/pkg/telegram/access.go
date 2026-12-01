package telegram

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

// AllowedChatsKey is the setting listing the chats (Telegram chat IDs,
// comma-separated) whose photos the bot accepts. Bot usernames are public and
// searchable, so without it anyone could fill the gallery and, with pushing
// on, put any picture on a frame.
const AllowedChatsKey = "telegram_allowed_chat_ids"

// Photos one chat may send per hour, so even an allowed one can't fill the
// disk by accident.
const photosPerChatPerHour = 20

// ParseChatIDs reads the setting; anything that isn't a chat ID is skipped.
func ParseChatIDs(s string) []int64 {
	var ids []int64
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if id, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

func formatChatIDs(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

type settingsStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
}

// chatAccess decides which chats the bot takes photos from. Handlers run
// concurrently, so claiming an unclaimed bot is done under a lock.
type chatAccess struct {
	mu       sync.Mutex
	settings settingsStore
	sent     map[int64][]time.Time // recent photos per chat
	now      func() time.Time
}

func newChatAccess(settings settingsStore) *chatAccess {
	return &chatAccess{settings: settings, sent: map[int64][]time.Time{}, now: time.Now}
}

// admit reports whether chatID may use the bot. While no chat is allowed yet,
// the first one to write claims it (claimed is then true): a bot set up
// before the allow-list existed keeps working for its owner.
func (a *chatAccess) admit(chatID int64) (allowed, claimed bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	raw, _ := a.settings.Get(AllowedChatsKey)
	ids := ParseChatIDs(raw)
	// Only a setting that is actually empty lets the first chat claim the
	// bot. One that holds text but no chat ID (a typo) refuses everyone
	// rather than handing the bot to whoever writes next.
	if len(ids) == 0 && strings.TrimSpace(raw) != "" {
		return false, false
	}
	if len(ids) == 0 {
		if err := a.settings.Set(AllowedChatsKey, formatChatIDs([]int64{chatID})); err != nil {
			return false, false
		}
		return true, true
	}
	for _, id := range ids {
		if id == chatID {
			return true, false
		}
	}
	return false, false
}

// takePhoto counts a photo from an allowed chat; false once it has sent
// photosPerChatPerHour in the last hour.
func (a *chatAccess) takePhoto(chatID int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	recent := a.sent[chatID][:0]
	for _, t := range a.sent[chatID] {
		if now.Sub(t) < time.Hour {
			recent = append(recent, t)
		}
	}
	if len(recent) >= photosPerChatPerHour {
		a.sent[chatID] = recent
		return false
	}
	a.sent[chatID] = append(recent, now)
	return true
}
