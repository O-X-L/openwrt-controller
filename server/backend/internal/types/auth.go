package types

import "time"

// User roles - see Roadmap.md F3. Admin manages users, API keys and global
// settings; read-write mutates devices/groups/settings/tasks; read-only can
// only view. RoleReadOnly is also the least-privileged fallback whenever a
// user's role is empty/unset (e.g. the pre-migration admin row before the
// startup backfill runs).
const (
	RoleAdmin     = "admin"
	RoleReadWrite = "read-write"
	RoleReadOnly  = "read-only"
)

// User is the account an APIToken/Session belongs to. One row ("admin") is
// always seeded on first startup (see db's seedInitialAdminPassword); further
// users are created through the admin-only user-management API
// (internal/apiserver/auth's user_* handlers). PasswordHash is never
// serialized - only ever compared via db.AuthStore.ValidatePassword, same
// convention as types.Device.ConnectKeyHash / types.APIToken.TokenHash.
type User struct {
	ID           int       `json:"id" gorm:"column:id;primaryKey"`
	Username     string    `json:"username" gorm:"column:username;uniqueIndex;not null"`
	PasswordHash string    `json:"-" gorm:"column:password_hash;not null;default:''"`
	Role         string    `json:"role" gorm:"column:role;not null;default:''"`
	CreatedAt    time.Time `json:"created_at" gorm:"column:created_at"`
}

// APIToken is a long-lived credential a User can exchange for a Session
// (POST /a/session) or present directly as an "Authorization: Bearer
// <token>" header on /api/* (see apiserver.AuthMiddleware) - e.g. for
// scripts/CI that don't want to deal with cookies at all. TokenHash is
// never serialized - only ever compared via db.AuthStore.ValidateAPIToken,
// same convention as types.Device.ConnectKeyHash.
type APIToken struct {
	ID         int        `json:"id" gorm:"column:id;primaryKey"`
	UserID     int        `json:"user_id" gorm:"column:user_id;not null;index"`
	TokenHash  string     `json:"-" gorm:"column:token_hash;not null"`
	Label      string     `json:"label" gorm:"column:label"`
	CreatedAt  time.Time  `json:"created_at" gorm:"column:created_at"`
	LastUsedAt *time.Time `json:"last_used_at" gorm:"column:last_used_at"`
	Revoked    bool       `json:"revoked" gorm:"column:revoked;not null;default:false"`

	// User is never populated/queried by application code - it exists
	// purely so AutoMigrate emits a real user_id -> users(id) ON DELETE
	// CASCADE constraint, matching this codebase's established convention
	// for a device-side FK (see Task.Device's doc comment).
	User User `json:"-" gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE"`
}

// Session is a browser login, created by exchanging a valid APIToken via
// POST /a/session (internal/apiserver/auth) and presented on every
// subsequent request as the "sid" HttpOnly cookie. ID is the raw session
// token itself, not hashed - unlike APIToken, a session is short-lived and
// looked up by exact ID on every request anyway, so hashing it would just
// mean re-hashing on every lookup for no real benefit against a token that
// already expires quickly (config.SessionIdleTimeout) - the same tradeoff
// already made for connect-key vs. session-token storage elsewhere in this
// codebase.
type Session struct {
	ID        string    `json:"-" gorm:"column:id;primaryKey"`
	UserID    int       `json:"-" gorm:"column:user_id;not null;index"`
	CSRFToken string    `json:"-" gorm:"column:csrf_token;not null"`
	CreatedAt time.Time `json:"-" gorm:"column:created_at"`
	ExpiresAt time.Time `json:"-" gorm:"column:expires_at"`

	// User is never populated/queried by application code - it exists
	// purely so AutoMigrate emits a real user_id -> users(id) ON DELETE
	// CASCADE constraint (see APIToken.User's identical doc comment).
	User User `json:"-" gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE"`
}
