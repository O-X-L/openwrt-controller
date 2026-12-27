package types

import "time"

// User roles - see Roadmap.md F3. Admin manages users, API keys and global
// settings; read-write mutates devices/groups/settings/tasks; read-only views
// only. RoleReadOnly is also the least-privileged fallback for an empty/unset
// role (e.g. the pre-migration admin row before the startup backfill).
const (
	RoleAdmin     = "admin"
	RoleReadWrite = "read-write"
	RoleReadOnly  = "read-only"
)

// User is the account an APIToken/Session belongs to. One row ("admin") is
// seeded on first startup (see db.seedInitialAdminPassword); further users
// come via the admin-only user-management API (internal/apiserver/auth user_*
// handlers). PasswordHash is never serialized - only compared via
// db.AuthStore.ValidatePassword, same convention as Device.ConnectKeyHash /
// APIToken.TokenHash.
type User struct {
	ID           int       `json:"id" gorm:"column:id;primaryKey"`
	Username     string    `json:"username" gorm:"column:username;uniqueIndex;not null"`
	PasswordHash string    `json:"-" gorm:"column:password_hash;not null;default:''"`
	Role         string    `json:"role" gorm:"column:role;not null;default:''"`
	CreatedAt    time.Time `json:"created_at" gorm:"column:created_at"`
}

// APIToken is a long-lived credential a User exchanges for a Session
// (POST /a/session) or presents as an "Authorization: Bearer <token>" header
// on /api/* (see apiserver.AuthMiddleware) - e.g. scripts/CI avoiding cookies.
// TokenHash is never serialized - only compared via
// db.AuthStore.ValidateAPIToken, same convention as Device.ConnectKeyHash.
type APIToken struct {
	ID         int        `json:"id" gorm:"column:id;primaryKey"`
	UserID     int        `json:"user_id" gorm:"column:user_id;not null;index"`
	TokenHash  string     `json:"-" gorm:"column:token_hash;not null"`
	Label      string     `json:"label" gorm:"column:label"`
	CreatedAt  time.Time  `json:"created_at" gorm:"column:created_at"`
	LastUsedAt *time.Time `json:"last_used_at" gorm:"column:last_used_at"`
	Revoked    bool       `json:"revoked" gorm:"column:revoked;not null;default:false"`

	// User exists only so AutoMigrate emits the user_id -> users(id) ON DELETE
	// CASCADE constraint (see Task.Device's doc comment).
	User User `json:"-" gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE"`
}

// Session is a browser login created by exchanging a valid APIToken via
// POST /a/session (internal/apiserver/auth), presented as the "sid" HttpOnly
// cookie. ID is the raw token, not hashed - sessions are short-lived
// (config.SessionIdleTimeout) and looked up by exact ID every request, so
// hashing only adds re-hash cost for no benefit (same connect-key vs.
// session-token tradeoff elsewhere).
type Session struct {
	ID        string    `json:"-" gorm:"column:id;primaryKey"`
	UserID    int       `json:"-" gorm:"column:user_id;not null;index"`
	CSRFToken string    `json:"-" gorm:"column:csrf_token;not null"`
	CreatedAt time.Time `json:"-" gorm:"column:created_at"`
	ExpiresAt time.Time `json:"-" gorm:"column:expires_at"`

	// User exists only so AutoMigrate emits the user_id -> users(id) ON DELETE
	// CASCADE constraint (see APIToken.User).
	User User `json:"-" gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE"`
}
