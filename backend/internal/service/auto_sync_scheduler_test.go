package service

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// schedRig is a scheduler whose config, configured state and sync outcome the
// test controls.
type schedRig struct {
	enabled    atomic.Bool
	configured atomic.Bool
	interval   time.Duration
	fail       atomic.Bool
	runs       atomic.Int32
	ran        chan struct{}
	block      chan struct{}
}

func newSchedRig(interval, retry time.Duration, settings *SettingsService) (*schedRig, *AutoSyncScheduler) {
	r := &schedRig{interval: interval, ran: make(chan struct{}, 16)}
	s := NewAutoSyncScheduler(AutoSyncSchedulerOptions{
		Name:          "test",
		Settings:      settings,
		IsRelevantKey: func(k string) bool { return k == "test_album" },
		IsConfigured:  r.configured.Load,
		GetConfig:     func() (bool, time.Duration) { return r.enabled.Load(), r.interval },
		RunSync: func() error {
			if r.block != nil {
				<-r.block
			}
			r.runs.Add(1)
			r.ran <- struct{}{}
			if r.fail.Load() {
				return errors.New("nas offline")
			}
			return nil
		},
		RetryInterval: retry,
	})
	return r, s
}

func waitRun(t *testing.T, r *schedRig) {
	t.Helper()
	select {
	case <-r.ran:
	case <-time.After(5 * time.Second):
		t.Fatal("sync did not run")
	}
}

func TestNextDelay(t *testing.T) {
	r, s := newSchedRig(time.Hour, 5*time.Minute, nil)

	assert.Equal(t, 24*time.Hour, s.nextDelay(), "disabled")
	r.enabled.Store(true)
	assert.Equal(t, 24*time.Hour, s.nextDelay(), "enabled but nothing selected")
	assert.True(t, s.warnedUnconfigured)
	r.configured.Store(true)
	assert.Equal(t, time.Duration(0), s.nextDelay(), "never synced: run now")
	assert.False(t, s.warnedUnconfigured, "the warning re-arms once configured")

	require.NoError(t, s.SyncNow())
	d := s.nextDelay()
	assert.InDelta(t, float64(time.Hour), float64(d), float64(time.Minute), "next run one interval after the success")

	s.lastSuccessAt = time.Now().Add(-2 * time.Hour)
	assert.Equal(t, time.Duration(0), s.nextDelay(), "overdue")

	r.fail.Store(true)
	assert.EqualError(t, s.SyncNow(), "nas offline")
	d = s.nextDelay()
	assert.InDelta(t, float64(5*time.Minute), float64(d), float64(time.Minute), "a failure retries after the retry interval")
}

func TestSyncNowRecordsTheLastError(t *testing.T) {
	r, s := newSchedRig(time.Hour, 0, nil)
	assert.Equal(t, 5*time.Minute, s.retryInterval, "the retry interval defaults to five minutes")

	r.fail.Store(true)
	require.Error(t, s.SyncNow())
	assert.Equal(t, "nas offline", s.LastError())
	assert.False(t, s.IsRunning())

	r.fail.Store(false)
	require.NoError(t, s.SyncNow())
	assert.Empty(t, s.LastError())
	assert.EqualValues(t, 2, r.runs.Load())
}

func TestSyncNowAsyncReportsRunningUntilDone(t *testing.T) {
	r, s := newSchedRig(time.Hour, time.Minute, nil)
	r.block = make(chan struct{})
	r.fail.Store(true)

	s.SyncNowAsync()
	assert.True(t, s.IsRunning(), "running from the moment it is queued")
	close(r.block)
	waitRun(t, r)
	deadline := time.Now().Add(5 * time.Second)
	for s.IsRunning() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	assert.False(t, s.IsRunning())
	assert.Equal(t, "nas offline", s.LastError())
}

func TestTryRunDueRunsOnlyWhenEnabledAndConfigured(t *testing.T) {
	r, s := newSchedRig(time.Hour, time.Minute, nil)
	s.tryRunDue()
	r.enabled.Store(true)
	s.tryRunDue()
	assert.Zero(t, r.runs.Load())

	r.configured.Store(true)
	s.tryRunDue()
	assert.EqualValues(t, 1, r.runs.Load())
	r.fail.Store(true)
	s.tryRunDue()
	assert.EqualValues(t, 2, r.runs.Load())
	assert.Equal(t, "nas offline", s.LastError())
}

func TestSchedulerLoopRunsDueSyncsAndRearmsOnSettingChange(t *testing.T) {
	settings := settingsWith(t, nil)
	r, s := newSchedRig(time.Hour, time.Hour, settings)
	s.Start()
	s.Start() // idempotent
	defer s.Stop()

	r.enabled.Store(true)
	r.configured.Store(true)
	// An unrelated key does not re-arm; the relevant one does, and the
	// never-synced source runs at once.
	require.NoError(t, settings.Set("other_key", "x"))
	require.NoError(t, settings.Set("test_album", "5"))
	waitRun(t, r)
	assert.EqualValues(t, 1, r.runs.Load())

	s.Stop()
	s.Stop() // safe twice
}
