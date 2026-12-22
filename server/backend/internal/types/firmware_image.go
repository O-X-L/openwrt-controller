package types

import "time"

// Firmware image sources (types.FirmwareImage.Source).
const (
	FirmwareSourceFirmwareSelector = "firmware-selector"
	FirmwareSourceUploaded          = "uploaded"
)

// FirmwareImage is one cached OpenWrt firmware image registered on the
// controller. The file itself lives on the data volume under
// config.GetFirmwareDir(); the row is the index plus the trusted checksum.
// Keyed per model; duplicates across models that share one platform/board image
// are deliberately kept for now.
type FirmwareImage struct {
	ID        int       `json:"id" gorm:"column:id;primaryKey"`
	Model     string    `json:"model" gorm:"column:model;not null;index"`
	Version   string    `json:"version" gorm:"column:version;not null"`
	Source    string    `json:"source" gorm:"column:source;not null"` // FirmwareSource*
	SourceURL string    `json:"source_url,omitempty" gorm:"column:source_url;not null;default:''"`
	// Comment is a free-text note the operator attaches to an image (e.g. to
	// tell two custom uploads for the same model apart) - empty for none.
	Comment   string    `json:"comment,omitempty" gorm:"column:comment;not null;default:''"`
	SHA256    string    `json:"sha256" gorm:"column:sha256;not null"`
	SizeBytes int64     `json:"size_bytes" gorm:"column:size_bytes;not null"`
	FilePath  string    `json:"-" gorm:"column:file_path;not null"`
	CachedAt  time.Time `json:"cached_at" gorm:"column:cached_at"`
	CreatedAt time.Time `json:"created_at" gorm:"column:created_at"`
}

// FirmwareDownloadToken authorizes exactly one device download of one cached
// firmware image (issued by the upgrade dispatch path, plan step 2). Single-use
// via deletion: the download handler deletes the row as its atomic claim, so a
// second request simply finds nothing. The FilePath is deliberately not on this
// row so a stale token can't leak a file location.
type FirmwareDownloadToken struct {
	ID              int       `json:"-" gorm:"column:id;primaryKey"`
	Token           string    `json:"-" gorm:"column:token;uniqueIndex;not null"`
	FirmwareImageID int       `json:"-" gorm:"column:firmware_image_id;not null;index"`
	DeviceID        int       `json:"-" gorm:"column:device_id;not null"`
	ExpiresAt       time.Time `json:"-" gorm:"column:expires_at;not null"`
	CreatedAt       time.Time `json:"-" gorm:"column:created_at"`
}
