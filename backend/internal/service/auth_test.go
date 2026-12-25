package service

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupAuthDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "auth.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.APIKey{}, &model.UserSession{}))
	return db
}

// TestAuthService_TokenLifecycle covers register/login, session + device token
// validation, secret enforcement, and revocation — the security-critical paths
// that previously had no test coverage.
func TestAuthService_TokenLifecycle(t *testing.T) {
	db := setupAuthDB(t)
	svc := NewAuthService(db, "secret-a")

	require.NoError(t, svc.Register("admin", "pw"))
	assert.Error(t, svc.Register("admin", "pw2"), "duplicate username must be rejected")

	// Login: good and bad credentials.
	sessTok, err := svc.Login("admin", "pw", "ua", "1.2.3.4")
	require.NoError(t, err)
	_, err = svc.Login("admin", "wrong", "ua", "1.2.3.4")
	assert.Error(t, err, "wrong password must fail")

	// Session token validates and carries the username.
	claims, err := svc.ValidateToken(sessTok)
	require.NoError(t, err)
	assert.Equal(t, "admin", claims.Username)

	var user model.User
	require.NoError(t, db.Where("username = ?", "admin").First(&user).Error)

	// Device token carries device id + "device" subject.
	devID := uint(7)
	devTok, err := svc.GenerateDeviceToken(user.ID, "admin", "frame", &devID)
	require.NoError(t, err)
	devClaims, err := svc.ValidateToken(devTok)
	require.NoError(t, err)
	assert.Equal(t, devID, devClaims.DeviceID)
	assert.Equal(t, "device", devClaims.Subject)

	// A token signed with a different secret must not validate.
	svcB := NewAuthService(db, "secret-b")
	_, err = svcB.ValidateToken(devTok)
	assert.Error(t, err, "token signed with secret-a must not validate under secret-b")

	// Revoking the API key invalidates the device token.
	require.NoError(t, svc.RevokeToken(user.ID, devClaims.KeyID))
	_, err = svc.ValidateToken(devTok)
	assert.Error(t, err, "revoked device token must fail validation")

	// Revoking the session invalidates the session token.
	require.NoError(t, svc.RevokeSession(user.ID, claims.KeyID))
	_, err = svc.ValidateToken(sessTok)
	assert.Error(t, err, "revoked session token must fail validation")
}

// TestAuthService_RejectsNonHS256 verifies the alg-confusion guard
// (jwt.WithValidMethods) — an alg=none token must be rejected.
func TestAuthService_RejectsNonHS256(t *testing.T) {
	db := setupAuthDB(t)
	svc := NewAuthService(db, "secret-a")

	claims := JWTClaims{
		UserID:   1,
		Username: "x",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	signed, err := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	require.NoError(t, err)

	_, err = svc.ValidateToken(signed)
	assert.Error(t, err, "alg=none token must be rejected")
}

// TestAuthService_RejectsLegacySecret: the hard-coded secret builds before
// v1.10.0 used is public, so a token signed with it -- device or session, with
// or without a real key ID -- must never validate.
func TestAuthService_RejectsLegacySecret(t *testing.T) {
	db := setupAuthDB(t)
	svc := NewAuthService(db, "new-random-secret")
	require.NoError(t, svc.Register("admin", "pw"))
	var user model.User
	require.NoError(t, db.Where("username = ?", "admin").First(&user).Error)
	devID := uint(3)
	// A real key on record, so only the signature can refuse the forgery
	_, err := svc.GenerateDeviceToken(user.ID, "admin", "frame", &devID)
	require.NoError(t, err)

	legacySigner := NewAuthService(db, legacyDefaultSecret)
	legacyDevTok, err := legacySigner.GenerateDeviceToken(user.ID, "admin", "frame", &devID)
	require.NoError(t, err)
	legacySessTok, err := legacySigner.Login("admin", "pw", "ua", "ip")
	require.NoError(t, err)
	forged := jwt.NewWithClaims(jwt.SigningMethodHS256, JWTClaims{
		UserID:           user.ID,
		RegisteredClaims: jwt.RegisteredClaims{Subject: "device"},
	})
	forgedTok, err := forged.SignedString([]byte(legacyDefaultSecret))
	require.NoError(t, err)

	for name, tok := range map[string]string{
		"legacy device token":  legacyDevTok,
		"legacy session token": legacySessTok,
		"forged keyless token": forgedTok,
	} {
		_, err := svc.ValidateToken(tok)
		assert.Error(t, err, name)
	}
}

// TestAuthService_RequiresKnownKey: a correctly signed token still needs a key
// on record that belongs to its user, so it stays revocable.
func TestAuthService_RequiresKnownKey(t *testing.T) {
	db := setupAuthDB(t)
	svc := NewAuthService(db, "secret")
	require.NoError(t, svc.Register("admin", "pw"))
	var user model.User
	require.NoError(t, db.Where("username = ?", "admin").First(&user).Error)
	devID := uint(4)
	devTok, err := svc.GenerateDeviceToken(user.ID, "admin", "frame", &devID)
	require.NoError(t, err)
	devClaims, err := svc.ValidateToken(devTok)
	require.NoError(t, err)

	sign := func(c JWTClaims) string {
		tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte("secret"))
		require.NoError(t, err)
		return tok
	}
	for name, c := range map[string]JWTClaims{
		"keyless device":  {UserID: user.ID, RegisteredClaims: jwt.RegisteredClaims{Subject: "device"}},
		"keyless session": {UserID: user.ID},
		"unknown key":     {UserID: user.ID, KeyID: 999, RegisteredClaims: jwt.RegisteredClaims{Subject: "device"}},
		"another user's key": {UserID: user.ID + 1, KeyID: devClaims.KeyID,
			RegisteredClaims: jwt.RegisteredClaims{Subject: "device"}},
	} {
		_, err := svc.ValidateToken(sign(c))
		assert.Error(t, err, name)
	}
}

// TestAuthService_RotateSecret verifies rotation invalidates existing tokens,
// and persists the new secret.
func TestAuthService_RotateSecret(t *testing.T) {
	db := setupAuthDB(t)
	require.NoError(t, NewAuthService(db, "x").Register("admin", "pw"))
	var user model.User
	require.NoError(t, db.Where("username = ?", "admin").First(&user).Error)

	svc := NewAuthService(db, "old-secret")
	devID := uint(5)
	oldTok, err := svc.GenerateDeviceToken(user.ID, "admin", "frame", &devID)
	require.NoError(t, err)
	_, err = svc.ValidateToken(oldTok)
	require.NoError(t, err)

	var captured string
	require.NoError(t, svc.RotateSecret(func(secret string) error {
		captured = secret
		return nil
	}))
	assert.Len(t, captured, 64, "rotated secret should be 32 random bytes as hex")

	// Old token no longer validates (secret changed).
	_, err = svc.ValidateToken(oldTok)
	assert.Error(t, err, "tokens issued before rotation must be invalidated")

	// A token minted after rotation validates.
	newTok, err := svc.GenerateDeviceToken(user.ID, "admin", "frame2", &devID)
	require.NoError(t, err)
	_, err = svc.ValidateToken(newTok)
	require.NoError(t, err, "tokens minted after rotation must validate")
}

// TestRotateSecret_PersistFailureKeepsOldSecret ensures a storage failure during
// rotation leaves the running secret intact (persist-first ordering).
func TestRotateSecret_PersistFailureKeepsOldSecret(t *testing.T) {
	db := setupAuthDB(t)
	require.NoError(t, NewAuthService(db, "x").Register("admin", "pw"))
	var user model.User
	require.NoError(t, db.Where("username = ?", "admin").First(&user).Error)

	svc := NewAuthService(db, "old-secret")
	devID := uint(9)
	tok, err := svc.GenerateDeviceToken(user.ID, "admin", "frame", &devID)
	require.NoError(t, err)

	err = svc.RotateSecret(func(string) error { return assert.AnError })
	require.Error(t, err)

	_, err = svc.ValidateToken(tok)
	require.NoError(t, err, "secret must be unchanged when persistence fails")
}

// A frame's stored device token is kept on save only while it is still the
// one GetOrGenerateDeviceToken stands in for: current secret, its own user,
// its key still bound to that frame, and naming that frame.
func TestAuthService_IsCurrentDeviceToken(t *testing.T) {
	db := setupAuthDB(t)
	svc := NewAuthService(db, "secret-a")
	devA, devB := uint(7), uint(8)
	tok, err := svc.GenerateDeviceToken(1, "admin", "frame", &devA)
	require.NoError(t, err)

	assert.True(t, svc.IsCurrentDeviceToken(tok, 1, devA))
	assert.False(t, svc.IsCurrentDeviceToken(tok, 2, devA), "another user")
	assert.False(t, svc.IsCurrentDeviceToken(tok, 1, devB), "another frame")
	assert.False(t, svc.IsCurrentDeviceToken("", 1, devA))
	assert.False(t, NewAuthService(db, "secret-b").IsCurrentDeviceToken(tok, 1, devA), "another secret")

	// Rebinding the key to another frame leaves the token naming the old one
	var key model.APIKey
	require.NoError(t, db.Where("device_id = ?", devA).First(&key).Error)
	require.NoError(t, svc.UpdateTokenDevice(1, key.ID, &devB))
	assert.False(t, svc.IsCurrentDeviceToken(tok, 1, devA), "key no longer bound to it")
	assert.False(t, svc.IsCurrentDeviceToken(tok, 1, devB), "token still names the old frame")

	require.NoError(t, svc.RevokeToken(1, key.ID))
	assert.False(t, svc.IsCurrentDeviceToken(tok, 1, devB), "revoked")
}

// Rebinding or unbinding a key in the UI changes which frame its token acts
// for at once, not only for tokens issued afterwards.
func TestDeviceTokenFollowsTheKeysCurrentBinding(t *testing.T) {
	db := setupAuthDB(t)
	svc := NewAuthService(db, "secret-a")
	require.NoError(t, svc.Register("admin", "pw"))
	var user model.User
	require.NoError(t, db.Where("username = ?", "admin").First(&user).Error)

	frame7 := uint(7)
	tok, err := svc.GenerateDeviceToken(user.ID, "admin", "frame", &frame7)
	require.NoError(t, err)
	claims, err := svc.ValidateToken(tok)
	require.NoError(t, err)
	var key model.APIKey
	require.NoError(t, db.First(&key, claims.KeyID).Error)

	frame9 := uint(9)
	require.NoError(t, svc.UpdateTokenDevice(user.ID, key.ID, &frame9))
	claims, err = svc.ValidateToken(tok)
	require.NoError(t, err)
	assert.Equal(t, frame9, claims.DeviceID)

	require.NoError(t, svc.UpdateTokenDevice(user.ID, key.ID, nil))
	claims, err = svc.ValidateToken(tok)
	require.NoError(t, err)
	assert.Zero(t, claims.DeviceID)
}

// A refresh under way while the secret is rotated must not outlive it.
func TestRefreshDoesNotSurviveARotation(t *testing.T) {
	db := setupAuthDB(t)
	svc := NewAuthService(db, "secret-a")
	require.NoError(t, svc.Register("admin", "pw"))
	tok, err := svc.Login("admin", "pw", "ua", "1.2.3.4")
	require.NoError(t, err)

	old := svc.secret()
	claims, err := svc.parseToken(tok, old)
	require.NoError(t, err)
	require.NoError(t, svc.RotateSecret(func(string) error { return nil }))
	fresh, err := svc.extendSession(claims, old)
	require.NoError(t, err)
	_, err = svc.ValidateToken(fresh)
	assert.Error(t, err)

	_, err = svc.RefreshSession(tok)
	assert.ErrorIs(t, err, ErrSessionRevoked)
}
