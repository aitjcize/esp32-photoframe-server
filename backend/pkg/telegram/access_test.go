package telegram

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

type memSettings struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSettings) Get(k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[k], nil
}

func (s *memSettings) Set(k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[k] = v
	return nil
}

// Anyone can find a bot's username, so only allowed chats get photos in. A bot
// set up before the list existed is claimed by the first chat to write to it.
func TestFirstChatClaimsTheBotAndOthersAreRefused(t *testing.T) {
	s := &memSettings{m: map[string]string{}}
	a := newChatAccess(s)

	allowed, claimed := a.admit(111)
	assert.True(t, allowed)
	assert.True(t, claimed)
	assert.Equal(t, "111", s.m[AllowedChatsKey])

	allowed, claimed = a.admit(111)
	assert.True(t, allowed)
	assert.False(t, claimed)

	allowed, claimed = a.admit(999)
	assert.False(t, allowed)
	assert.False(t, claimed)
	assert.Equal(t, "111", s.m[AllowedChatsKey])

	// Added by the owner in the settings
	s.m[AllowedChatsKey] = "111, -100222"
	allowed, _ = a.admit(-100222)
	assert.True(t, allowed)
}

// Two chats writing at once to an unclaimed bot: exactly one claims it.
func TestOnlyOneChatClaimsAnUnclaimedBot(t *testing.T) {
	s := &memSettings{m: map[string]string{}}
	a := newChatAccess(s)
	var wg sync.WaitGroup
	results := make([]bool, 20)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], _ = a.admit(int64(1000 + i))
		}(i)
	}
	wg.Wait()
	n := 0
	for _, ok := range results {
		if ok {
			n++
		}
	}
	assert.Equal(t, 1, n)
	assert.Len(t, ParseChatIDs(s.m[AllowedChatsKey]), 1)
}

func TestPhotosPerChatAreLimitedPerHour(t *testing.T) {
	a := newChatAccess(&memSettings{m: map[string]string{}})
	now := time.Unix(1_800_000_000, 0)
	a.now = func() time.Time { return now }
	for i := 0; i < photosPerChatPerHour; i++ {
		assert.True(t, a.takePhoto(1))
	}
	assert.False(t, a.takePhoto(1))
	assert.True(t, a.takePhoto(2), "per chat")
	now = now.Add(time.Hour)
	assert.True(t, a.takePhoto(1), "an hour later")
}

func TestParseChatIDs(t *testing.T) {
	assert.Equal(t, []int64{1, -1002, 3}, ParseChatIDs(" 1, -1002\n3, bogus,"))
	assert.Empty(t, ParseChatIDs(""))
}

// A list that holds text but no chat ID (a typo) refuses everyone: only an
// empty setting lets the first chat claim the bot.
func TestMalformedAllowListRefusesEveryone(t *testing.T) {
	for _, raw := range []string{"abc", "my chat", ",,"} {
		s := &memSettings{m: map[string]string{AllowedChatsKey: raw}}
		allowed, claimed := newChatAccess(s).admit(111)
		assert.False(t, allowed, raw)
		assert.False(t, claimed, raw)
		assert.Equal(t, raw, s.m[AllowedChatsKey], raw)
	}
	s := &memSettings{m: map[string]string{AllowedChatsKey: "  "}}
	allowed, claimed := newChatAccess(s).admit(111)
	assert.True(t, allowed)
	assert.True(t, claimed)
}
