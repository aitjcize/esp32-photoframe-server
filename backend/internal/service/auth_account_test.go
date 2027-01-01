package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

func adminUser(t *testing.T, svc *AuthService) model.User {
	t.Helper()
	require.NoError(t, svc.Register("admin", "pw"))
	var u model.User
	require.NoError(t, svc.db.Where("username = ?", "admin").First(&u).Error)
	return u
}

func TestGetOrGenerateDeviceTokenReusesTheKey(t *testing.T) {
	svc := NewAuthService(setupAuthDB(t), "s")
	u := adminUser(t, svc)
	dev := uint(7)

	first, err := svc.GetOrGenerateDeviceToken(u.ID, u.Username, "Hall", &dev)
	require.NoError(t, err)
	second, err := svc.GetOrGenerateDeviceToken(u.ID, u.Username, "Hall", &dev)
	require.NoError(t, err)
	keys, err := svc.ListTokens(u.ID)
	require.NoError(t, err)
	assert.Len(t, keys, 1, "the second call reuses the device's key")
	assert.True(t, svc.IsCurrentDeviceToken(first, u.ID, dev))
	assert.True(t, svc.IsCurrentDeviceToken(second, u.ID, dev))
	assert.False(t, svc.IsCurrentDeviceToken(second, u.ID, dev+1), "names another frame")

	// Without a device, keys are matched by name.
	a, err := svc.GetOrGenerateDeviceToken(u.ID, u.Username, "Spare", nil)
	require.NoError(t, err)
	b, err := svc.GetOrGenerateDeviceToken(u.ID, u.Username, "Spare", nil)
	require.NoError(t, err)
	claimsA, err := svc.ValidateToken(a)
	require.NoError(t, err)
	claimsB, err := svc.ValidateToken(b)
	require.NoError(t, err)
	assert.Equal(t, claimsA.KeyID, claimsB.KeyID)
	keys, _ = svc.ListTokens(u.ID)
	assert.Len(t, keys, 2)
}

func TestListSessionsShowsOnlyLiveOnes(t *testing.T) {
	svc := NewAuthService(setupAuthDB(t), "s")
	u := adminUser(t, svc)
	count, err := svc.UserCount()
	require.NoError(t, err)
	assert.EqualValues(t, 1, count)

	_, err = svc.Login("admin", "pw", "browser-a", "10.0.0.1")
	require.NoError(t, err)
	_, err = svc.Login("admin", "pw", "browser-b", "10.0.0.2")
	require.NoError(t, err)
	sessions, err := svc.ListSessions(u.ID)
	require.NoError(t, err)
	require.Len(t, sessions, 2)
	assert.ElementsMatch(t, []string{"browser-a", "browser-b"}, []string{sessions[0].UserAgent, sessions[1].UserAgent})

	require.NoError(t, svc.RevokeSession(u.ID, sessions[0].ID))
	sessions, _ = svc.ListSessions(u.ID)
	assert.Len(t, sessions, 1)
	other, _ := svc.ListSessions(u.ID + 1)
	assert.Empty(t, other)
}

func TestUpdateAccount(t *testing.T) {
	svc := NewAuthService(setupAuthDB(t), "s")
	u := adminUser(t, svc)
	require.NoError(t, svc.Register("bob", "bpw"))

	cases := []struct {
		name                  string
		old, newUser, newPass string
		wantErr               string
	}{
		{"wrong password", "nope", "", "x", "invalid current password"},
		{"taken username", "pw", "bob", "", "username already taken"},
	}
	for _, tc := range cases {
		assert.EqualError(t, svc.UpdateAccount(u.ID, 0, tc.old, tc.newUser, tc.newPass), tc.wantErr, tc.name)
	}
	assert.EqualError(t, svc.UpdateAccount(999, 0, "pw", "", ""), "user not found")

	// Same username is fine; only the password changes.
	require.NoError(t, svc.UpdateAccount(u.ID, 0, "pw", "admin", "pw2"))
	_, err := svc.Login("admin", "pw", "ua", "ip")
	assert.Error(t, err)
	_, err = svc.Login("admin", "pw2", "ua", "ip")
	assert.NoError(t, err)

	require.NoError(t, svc.UpdateAccount(u.ID, 0, "pw2", "root", ""))
	_, err = svc.Login("root", "pw2", "ua", "ip")
	assert.NoError(t, err, "a rename keeps the password")
}

// A login or an account change that checked the password just before it was
// changed must not go through with the old one.
func TestAPasswordCheckedBeforeItChangedIsRefused(t *testing.T) {
	svc := NewAuthService(setupAuthDB(t), "s")
	stale := adminUser(t, svc)
	require.NoError(t, svc.UpdateAccount(stale.ID, 0, "pw", "", "new-pw"))

	_, err := svc.generateToken(&stale, "ua", "10.0.0.1")
	assert.EqualError(t, err, "invalid credentials")
	sessions, err := svc.ListSessions(stale.ID)
	require.NoError(t, err)
	assert.Empty(t, sessions)

	renamed := stale
	renamed.Username = "root"
	assert.EqualError(t, svc.saveAccount(renamed, stale.Password, 0), "invalid current password")
	_, err = svc.Login("admin", "new-pw", "ua", "10.0.0.1")
	assert.NoError(t, err)
}

// A key to build pages with is never taken for a frame's, nor made one.
func TestPagesToken(t *testing.T) {
	svc := NewAuthService(setupAuthDB(t), "s")
	u := adminUser(t, svc)
	token, err := svc.GenerateAgentToken(u.ID, u.Username, "Hall", model.ScopePages)
	require.NoError(t, err)
	claims, err := svc.ValidateToken(token)
	require.NoError(t, err)
	assert.Equal(t, model.ScopePages, claims.Scope)
	// To a server from before scopes it is a key of no frame. As a login it
	// would stand for the session with its number.
	assert.True(t, claims.IsDevice())
	assert.Zero(t, claims.DeviceID)

	frame, err := svc.GetOrGenerateDeviceToken(u.ID, u.Username, "Hall", nil)
	require.NoError(t, err)
	other, err := svc.ValidateToken(frame)
	require.NoError(t, err)
	assert.NotEqual(t, claims.KeyID, other.KeyID)
	assert.Empty(t, other.Scope)

	hall := uint(1)
	assert.ErrorIs(t, svc.UpdateTokenDevice(u.ID, claims.KeyID, &hall), ErrTokenNotFound)
	_, err = svc.RefreshSession(token)
	assert.ErrorIs(t, err, ErrSessionRevoked)
	require.NoError(t, svc.RevokeToken(u.ID, claims.KeyID))
	_, err = svc.ValidateToken(token)
	assert.Error(t, err)
}
