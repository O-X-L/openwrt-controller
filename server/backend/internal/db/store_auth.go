package db

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"controller/internal/config"
	"controller/internal/types"
	"controller/internal/util"
)

// AdminUsername is the bootstrap identity seeded on first startup (see
// seedInitialAdminPassword). It can never be deleted or demoted - it is the
// one guaranteed way back in if every other admin account is lost.
const AdminUsername = "admin"

type DefaultAuthStore struct {
	DB *gorm.DB
}

// CreateUser inserts a new User with an already-hashed password and role.
// Callers (the admin-only user-management API) hash the plaintext password
// first via util.Argon2HashSecret; only OWC_INITIAL_ADMIN_PWD_HASH comes in
// pre-hashed.
func (s *DefaultAuthStore) CreateUser(username, passwordHash, role string) (types.User, error) {
	user := types.User{Username: username, PasswordHash: passwordHash, Role: role}
	if err := s.DB.Create(&user).Error; err != nil {
		return types.User{}, err
	}
	return user, nil
}

func (s *DefaultAuthStore) GetUser(id int) (types.User, error) {
	var user types.User
	if err := s.DB.First(&user, id).Error; err != nil {
		return types.User{}, translateNotFound(err)
	}
	return user, nil
}

func (s *DefaultAuthStore) GetUserByUsername(username string) (types.User, error) {
	var user types.User
	if err := s.DB.Where("username = ?", username).First(&user).Error; err != nil {
		return types.User{}, translateNotFound(err)
	}
	return user, nil
}

func (s *DefaultAuthStore) ListUsers() ([]types.User, error) {
	users := []types.User{}
	if err := s.DB.Order("id ASC").Find(&users).Error; err != nil {
		return nil, err
	}
	return users, nil
}

func (s *DefaultAuthStore) UpdateUserRole(id int, role string) error {
	res := s.DB.Model(&types.User{}).Where("id = ?", id).Update("role", role)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

func (s *DefaultAuthStore) SetUserPassword(id int, passwordHash string) error {
	res := s.DB.Model(&types.User{}).Where("id = ?", id).Update("password_hash", passwordHash)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

func (s *DefaultAuthStore) DeleteUser(id int) error {
	res := s.DB.Delete(&types.User{}, id)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// HasAnyUser reports whether at least one User row exists - the startup
// seeding trigger (see seedInitialAdminPassword): a genuinely fresh DB has
// none, and then OWC_INITIAL_ADMIN_PWD_HASH is required to bootstrap.
func (s *DefaultAuthStore) HasAnyUser() (bool, error) {
	var count int64
	if err := s.DB.Model(&types.User{}).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// ValidatePassword returns the user for a matching username+password pair, or
// ErrNotFound when either the username is unknown or the password is wrong -
// deliberately indistinguishable so a caller can't enumerate usernames.
func (s *DefaultAuthStore) ValidatePassword(username, password string) (types.User, error) {
	var user types.User
	if err := s.DB.Where("username = ?", username).First(&user).Error; err != nil {
		return types.User{}, translateNotFound(err)
	}
	ok, err := util.Argon2CompareSecret(password, user.PasswordHash)
	if err != nil || !ok {
		return types.User{}, ErrNotFound
	}
	return user, nil
}

// CreateAPIToken returns the raw token exactly once - only its Argon2 hash
// is ever persisted (types.APIToken.TokenHash), matching the same
// generate-once/hash-at-rest convention already used for a device's
// connect_key (util.GenerateConnectKey/Argon2HashSecret). The raw token
// itself is a UUID4 (github.com/google/uuid), not a raw util.GenerateToken
// blob - a fixed, recognizable format a human can glance at/paste
// reliably, backed by crypto/rand so entropy is still cryptographically
// sound. Never UUID5: that's a deterministic hash of a namespace+name, the
// opposite of what a random secret needs.
func (s *DefaultAuthStore) CreateAPIToken(userID int, label string) (string, types.APIToken, error) {
	raw, err := uuid.NewRandom()
	if err != nil {
		return "", types.APIToken{}, err
	}
	hash, err := util.Argon2HashSecret(raw.String())
	if err != nil {
		return "", types.APIToken{}, err
	}

	tok := types.APIToken{UserID: userID, TokenHash: hash, Label: label}
	if err := s.DB.Create(&tok).Error; err != nil {
		return "", types.APIToken{}, err
	}
	return raw.String(), tok, nil
}

// ListAPITokens returns the user's active (non-revoked) tokens - revoked ones
// are omitted so the management UI reflects "keys that still work".
func (s *DefaultAuthStore) ListAPITokens(userID int) ([]types.APIToken, error) {
	tokens := []types.APIToken{}
	if err := s.DB.Where("user_id = ? AND revoked = ?", userID, false).Order("id ASC").Find(&tokens).Error; err != nil {
		return nil, err
	}
	return tokens, nil
}

// GetAPIToken returns a single APIToken by ID - used by the delete handler
// to enforce ownership (a user may only revoke their own tokens; admin may
// revoke any).
func (s *DefaultAuthStore) GetAPIToken(id int) (types.APIToken, error) {
	var tok types.APIToken
	if err := s.DB.First(&tok, id).Error; err != nil {
		return types.APIToken{}, translateNotFound(err)
	}
	return tok, nil
}

func (s *DefaultAuthStore) RevokeAPIToken(id int) error {
	res := s.DB.Model(&types.APIToken{}).Where("id = ?", id).Update("revoked", true)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// ValidateAPIToken hashes rawToken and compares it against every
// non-revoked APIToken's stored hash - Argon2's output is salted per-hash
// (see util.Argon2HashSecret), so there is no deterministic lookup key to
// index on the way there is for e.g. a device's connect_id; this is fine at
// admin-token volumes (a handful of tokens, not thousands). rawToken is
// parsed and re-stringified to its canonical lowercase UUID4 form first, so
// a token pasted with different casing (e.g. from a tool that uppercases
// UUIDs) still matches what CreateAPIToken hashed at rest.
func (s *DefaultAuthStore) ValidateAPIToken(rawToken string) (types.User, types.APIToken, error) {
	parsed, err := uuid.Parse(rawToken)
	if err != nil {
		return types.User{}, types.APIToken{}, ErrNotFound
	}
	normalized := parsed.String()

	var candidates []types.APIToken
	if err := s.DB.Where("revoked = ?", false).Find(&candidates).Error; err != nil {
		return types.User{}, types.APIToken{}, err
	}

	for _, tok := range candidates {
		ok, err := util.Argon2CompareSecret(normalized, tok.TokenHash)
		if err != nil || !ok {
			continue
		}

		now := time.Now()
		if err := s.DB.Model(&types.APIToken{}).Where("id = ?", tok.ID).Update("last_used_at", now).Error; err != nil {
			return types.User{}, types.APIToken{}, err
		}

		var user types.User
		if err := s.DB.First(&user, tok.UserID).Error; err != nil {
			return types.User{}, types.APIToken{}, translateNotFound(err)
		}
		return user, tok, nil
	}
	return types.User{}, types.APIToken{}, ErrNotFound
}

func (s *DefaultAuthStore) CreateSession(userID int) (types.Session, error) {
	now := time.Now()
	sess := types.Session{
		ID:        util.GenerateToken(32),
		UserID:    userID,
		CSRFToken: util.GenerateToken(32),
		CreatedAt: now,
		ExpiresAt: now.Add(config.SessionIdleTimeout),
	}
	if err := s.DB.Create(&sess).Error; err != nil {
		return types.Session{}, err
	}
	return sess, nil
}

// GetSession returns ErrNotFound for an expired session too, not just a
// missing one - callers (apiserver.AuthMiddleware) don't need to
// distinguish the two, both mean "not logged in."
func (s *DefaultAuthStore) GetSession(id string) (types.Session, error) {
	var sess types.Session
	if err := s.DB.Where("id = ?", id).First(&sess).Error; err != nil {
		return types.Session{}, translateNotFound(err)
	}
	if time.Now().After(sess.ExpiresAt) {
		return types.Session{}, ErrNotFound
	}
	return sess, nil
}

// DeleteSession is idempotent - a missing/already-deleted session isn't an
// error, matching HandleSessionDelete's "logout always succeeds" contract.
func (s *DefaultAuthStore) DeleteSession(id string) error {
	return s.DB.Where("id = ?", id).Delete(&types.Session{}).Error
}
