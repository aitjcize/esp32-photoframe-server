package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// legacyDefaultSecret is the hard-coded secret builds before v1.10.0 signed
// tokens with when no JWT_SECRET was configured. It is public, so nothing
// signed with it is accepted; it is only recognised to tell the owner which
// frames still hold such a token.
const legacyDefaultSecret = "default-insecure-secret-change-me"

// ErrSessionRevoked: the token's login session is no longer on record.
var ErrSessionRevoked = errors.New("session revoked or expired")

// ErrTokenNotFound: there is no such key, or it isn't one for a frame.
var ErrTokenNotFound = errors.New("there is no frame token with this number")

type AuthService struct {
	db *gorm.DB
	// mu guards jwtSecret, which RotateSecret can swap at runtime while
	// requests are validating/signing tokens.
	mu        sync.RWMutex
	jwtSecret []byte
}

// secret returns the current signing secret under a read lock.
func (s *AuthService) secret() []byte {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.jwtSecret
}

// RotateSecret generates a fresh random signing secret, persists it via the
// supplied callback, then swaps it in. Every
// existing token (admin sessions AND device tokens) is invalidated — the admin
// must re-login and device tokens must be regenerated. Persist first so a
// storage failure leaves the running secret unchanged.
func (s *AuthService) RotateSecret(persist func(secret string) error) error {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return err
	}
	newSecret := hex.EncodeToString(buf)
	if err := persist(newSecret); err != nil {
		return err
	}
	s.mu.Lock()
	s.jwtSecret = []byte(newSecret)
	s.mu.Unlock()
	return nil
}

type JWTClaims struct {
	UserID   uint   `json:"user_id"`
	Username string `json:"username"`
	KeyID    uint   `json:"key_id,omitempty"`
	DeviceID uint   `json:"device_id,omitempty"`
	// That of the key on record. Not in the token: a server too old to know it
	// takes the token for one of no frame, never for a login.
	Scope string `json:"-"`
	jwt.RegisteredClaims
}

// IsDevice reports whether these are the claims of a key, of a frame unless
// it has a scope, rather than a login session's.
func (c *JWTClaims) IsDevice() bool {
	return c.Subject == "device"
}

// NewAuthService builds the auth service. The caller resolves `secret`
// (env → persisted → generated), so it should never be empty.
func NewAuthService(db *gorm.DB, secret string) *AuthService {
	if secret == "" {
		log.Println("WARNING: empty JWT secret passed to NewAuthService — tokens cannot be trusted")
	}
	return &AuthService{
		db:        db,
		jwtSecret: []byte(secret),
	}
}

// UserCount returns the number of registered users.
func (s *AuthService) UserCount() (int64, error) {
	var count int64
	err := s.db.Model(&model.User{}).Count(&count).Error
	return count, err
}

func (s *AuthService) Register(username, password string) error {
	// Check if user exists
	var count int64
	s.db.Model(&model.User{}).Where("username = ?", username).Count(&count)
	if count > 0 {
		return errors.New("username already exists")
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	user := model.User{
		Username: username,
		Password: string(hashedPassword),
	}

	return s.db.Create(&user).Error
}

func (s *AuthService) Login(username, password, userAgent, ip string) (string, error) {
	var user model.User
	if err := s.db.Where("username = ?", username).First(&user).Error; err != nil {
		return "", errors.New("invalid credentials")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)); err != nil {
		return "", errors.New("invalid credentials")
	}

	return s.generateToken(&user, userAgent, ip)
}

// sessionLifetime is how long a login lasts without a refresh.
const sessionLifetime = 30 * 24 * time.Hour

// generateToken logs in user, whose password was just checked.
func (s *AuthService) generateToken(user *model.User, userAgent, ip string) (string, error) {
	// Generate a session ID (just a random string for now, or use UUID)
	// For simplicity, we'll let the DB allocate an ID, but we need something in the token to link them.
	// Actually, we can create the session first.
	session := model.UserSession{
		UserID:    user.ID,
		UserAgent: userAgent,
		IP:        ip,
		ExpiresAt: time.Now().Add(sessionLifetime),
		TokenID:   "", // Will be populated after token generation if we use JTI
	}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&session).Error; err != nil {
			return err
		}
		// Changed since it was checked: that signed out every other login. Read
		// after the insert, which holds off other writers
		var same int64
		if err := tx.Model(&model.User{}).Where("id = ? AND password = ?", user.ID, user.Password).Count(&same).Error; err != nil {
			return err
		}
		if same == 0 {
			return errors.New("invalid credentials")
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	return sessionToken(user, session, s.secret())
}

// RefreshSession extends the login session of token and returns a new token
// for it. The old one works until it expires, so a lost reply doesn't log
// anyone out.
func (s *AuthService) RefreshSession(token string) (string, error) {
	// One secret throughout: after a rotation in between, the new token must
	// be as invalid as the old one
	secret := s.secret()
	claims, err := s.parseToken(token, secret)
	if err != nil || claims.IsDevice() {
		return "", ErrSessionRevoked
	}
	return s.extendSession(claims, secret)
}

func (s *AuthService) extendSession(claims *JWTClaims, secret []byte) (string, error) {
	var user model.User
	if err := s.db.First(&user, claims.UserID).Error; err != nil {
		return "", err
	}
	session := model.UserSession{ID: claims.KeyID, ExpiresAt: time.Now().Add(sessionLifetime)}
	// An update, not a save: a session revoked meanwhile must stay gone
	result := s.db.Model(&model.UserSession{}).Where("id = ? AND user_id = ?", session.ID, user.ID).
		Update("expires_at", session.ExpiresAt)
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected == 0 {
		return "", ErrSessionRevoked
	}
	return sessionToken(&user, session, secret)
}

func sessionToken(user *model.User, session model.UserSession, secret []byte) (string, error) {
	claims := JWTClaims{
		UserID:   user.ID,
		Username: user.Username,
		KeyID:    session.ID, // Reuse KeyID field for SessionID since it serves same purpose (identifying the key/session)
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(session.ExpiresAt),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString(secret)
	if err != nil {
		return "", err
	}

	// Update session with token signature (optional, but good for security)
	// For now, ID is enough.
	return tokenString, nil
}

func (s *AuthService) GenerateDeviceToken(userID uint, username string, name string, deviceID *uint) (string, error) {
	// Create API Key record
	apiKey := model.APIKey{
		UserID:   userID,
		DeviceID: deviceID,
		Name:     name,
	}
	if err := s.db.Create(&apiKey).Error; err != nil {
		return "", err
	}

	return s.tokenOf(apiKey, username)
}

// GenerateAgentToken makes a key for an AI agent, for what scope says and
// nothing else.
func (s *AuthService) GenerateAgentToken(userID uint, username, name, scope string) (string, error) {
	apiKey := model.APIKey{UserID: userID, Name: name, Scope: scope}
	if err := s.db.Create(&apiKey).Error; err != nil {
		return "", err
	}
	return s.tokenOf(apiKey, username)
}

func (s *AuthService) tokenOf(apiKey model.APIKey, username string) (string, error) {
	var devID uint
	if apiKey.DeviceID != nil {
		devID = *apiKey.DeviceID
	}
	claims := JWTClaims{
		UserID:   apiKey.UserID,
		Username: username,
		KeyID:    apiKey.ID,
		DeviceID: devID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(87600 * time.Hour)), // 10 years
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Subject:   "device",
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret())
}

func (s *AuthService) GetOrGenerateDeviceToken(userID uint, username string, name string, deviceID *uint) (string, error) {
	// Look for existing key for this device
	var apiKey model.APIKey
	query := s.db.Where("user_id = ? AND scope = ''", userID)
	if deviceID != nil {
		query = query.Where("device_id = ?", *deviceID)
	} else {
		query = query.Where("name = ?", name)
	}
	if err := query.First(&apiKey).Error; err == nil {
		// Reuse existing key — regenerate JWT from it
		return s.tokenOf(apiKey, username)
	}
	// No existing key — create a new one
	return s.GenerateDeviceToken(userID, username, name, deviceID)
}

// IsCurrentDeviceToken reports whether token is a device token that
// GetOrGenerateDeviceToken would stand in for: signed with the current secret,
// unexpired, naming deviceID (a key rebound to another frame keeps its old
// tokens naming the old one), and issued from the user's unrevoked key for
// deviceID. Keeping
// such a token, rather than signing a fresh one, leaves a frame's stored config
// unchanged when nothing else in it is.
func (s *AuthService) IsCurrentDeviceToken(token string, userID uint, deviceID uint) bool {
	if token == "" {
		return false
	}
	claims, err := s.parseToken(token, s.secret())
	if err != nil || claims.Subject != "device" || claims.UserID != userID || claims.KeyID == 0 ||
		claims.DeviceID != deviceID {
		return false
	}
	var apiKey model.APIKey
	if err := s.db.First(&apiKey, claims.KeyID).Error; err != nil {
		return false
	}
	return apiKey.UserID == userID && apiKey.DeviceID != nil && *apiKey.DeviceID == deviceID
}

// parseToken verifies the signature (HS256 only) with the given secret and
// returns the claims if the token is structurally valid.
func (s *AuthService) parseToken(tokenString string, secret []byte) (*JWTClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &JWTClaims{}, func(token *jwt.Token) (interface{}, error) {
		return secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*JWTClaims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}
	return claims, nil
}

// ValidateToken accepts a token signed with the current secret that names a
// key still on record: a device token's API key, or a login session. Which
// routes each kind may use is the middleware's call (claims.IsDevice).
func (s *AuthService) ValidateToken(tokenString string) (*JWTClaims, error) {
	claims, err := s.parseToken(tokenString, s.secret())
	if err != nil {
		if legacy, lerr := s.parseToken(tokenString, []byte(legacyDefaultSecret)); lerr == nil &&
			legacy.IsDevice() {
			log.Printf("auth: refused a device token for device %d signed with the old built-in "+
				"secret; open the device in Edit Device and save to give the frame a new token",
				legacy.DeviceID)
		}
		return nil, err
	}
	// Every token this server has issued since v1.4.6 names its key; one
	// without could not be revoked
	if claims.KeyID == 0 {
		return nil, errors.New("token names no key")
	}

	if claims.IsDevice() {
		var apiKey model.APIKey
		if err := s.db.First(&apiKey, claims.KeyID).Error; err != nil || apiKey.UserID != claims.UserID {
			return nil, errors.New("token revoked")
		}
		// The key's binding as it is now, not as it was when the token was
		// issued: rebinding a key in the UI (or unbinding it) must change
		// which frame its token acts for. Also covers tokens issued before
		// keys named their device.
		claims.DeviceID = 0
		claims.Scope = apiKey.Scope
		if apiKey.DeviceID != nil {
			claims.DeviceID = *apiKey.DeviceID
		}
		return claims, nil
	}

	var count int64
	s.db.Model(&model.UserSession{}).Where("id = ? AND user_id = ?", claims.KeyID, claims.UserID).Count(&count)
	if count == 0 {
		return nil, ErrSessionRevoked
	}
	return claims, nil
}

func (s *AuthService) ListTokens(userID uint) ([]model.APIKey, error) {
	var tokens []model.APIKey
	err := s.db.Where("user_id = ?", userID).Find(&tokens).Error
	return tokens, err
}

func (s *AuthService) UpdateTokenDevice(userID uint, tokenID uint, deviceID *uint) error {
	// One with a scope must not become a frame's
	res := s.db.Model(&model.APIKey{}).Where("user_id = ? AND id = ? AND scope = ''", userID, tokenID).Update("device_id", deviceID)
	if res.Error == nil && res.RowsAffected == 0 {
		return ErrTokenNotFound
	}
	return res.Error
}

func (s *AuthService) RevokeToken(userID uint, tokenID uint) error {
	return s.db.Where("user_id = ? AND id = ?", userID, tokenID).Delete(&model.APIKey{}).Error
}

func (s *AuthService) ListSessions(userID uint) ([]model.UserSession, error) {
	var sessions []model.UserSession
	err := s.db.Where("user_id = ? AND expires_at > ?", userID, time.Now()).Find(&sessions).Error
	return sessions, err
}

func (s *AuthService) RevokeSession(userID uint, sessionID uint) error {
	return s.db.Where("user_id = ? AND id = ?", userID, sessionID).Delete(&model.UserSession{}).Error
}

// UpdateAccount changes the username, the password or both. A new password
// signs out every login but keepSession, the one it was changed from. Frames
// keep their tokens.
func (s *AuthService) UpdateAccount(userID, keepSession uint, oldPassword, newUsername, newPassword string) error {
	var user model.User
	if err := s.db.First(&user, userID).Error; err != nil {
		return errors.New("user not found")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(oldPassword)); err != nil {
		return errors.New("invalid current password")
	}
	checked := user.Password

	if newUsername != "" && newUsername != user.Username {
		var count int64
		s.db.Model(&model.User{}).Where("username = ?", newUsername).Count(&count)
		if count > 0 {
			return errors.New("username already taken")
		}
		user.Username = newUsername
	}

	if newPassword != "" {
		hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		user.Password = string(hashedPassword)
	}

	return s.saveAccount(user, checked, keepSession)
}

// saveAccount stores user, unless its password is no longer the checked one.
func (s *AuthService) saveAccount(user model.User, checked string, keepSession uint) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.User{}).Where("id = ? AND password = ?", user.ID, checked).
			Updates(map[string]any{"username": user.Username, "password": user.Password})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("invalid current password")
		}
		if user.Password == checked {
			return nil
		}
		return tx.Where("user_id = ? AND id <> ?", user.ID, keepSession).Delete(&model.UserSession{}).Error
	})
}
