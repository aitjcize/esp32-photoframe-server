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
		assert.EqualError(t, svc.UpdateAccount(u.ID, tc.old, tc.newUser, tc.newPass), tc.wantErr, tc.name)
	}
	assert.EqualError(t, svc.UpdateAccount(999, "pw", "", ""), "user not found")

	// Same username is fine; only the password changes.
	require.NoError(t, svc.UpdateAccount(u.ID, "pw", "admin", "pw2"))
	_, err := svc.Login("admin", "pw", "ua", "ip")
	assert.Error(t, err)
	_, err = svc.Login("admin", "pw2", "ua", "ip")
	assert.NoError(t, err)

	require.NoError(t, svc.UpdateAccount(u.ID, "pw2", "root", ""))
	_, err = svc.Login("root", "pw2", "ua", "ip")
	assert.NoError(t, err, "a rename keeps the password")
}
