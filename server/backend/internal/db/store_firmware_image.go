package db

import (
	"fmt"
	"time"

	"gorm.io/gorm"

	"controller/internal/types"
)

// minFirmwareDownloadTokenLen is the floor for an issued download token - a
// capability that lets a device download an image, so a weak/short one must
// be rejected at creation. util.GenerateToken(32) yields 43 chars, so this
// only ever trips on a programmer mistake.
const minFirmwareDownloadTokenLen = 32

// FirmwareImageStore backs types.FirmwareImage and types.FirmwareDownloadToken -
// the controller-side firmware-image cache.
type FirmwareImageStore interface {
	CreateFirmwareImage(img types.FirmwareImage) (types.FirmwareImage, error)
	GetFirmwareImageByID(id int) (types.FirmwareImage, error)
	GetFirmwareImageByModelVersionSource(model, version, source string) (types.FirmwareImage, error)
	ListFirmwareImages() ([]types.FirmwareImage, error)
	ListFirmwareImagesByModel(model string) ([]types.FirmwareImage, error)
	DeleteFirmwareImage(id int) error

	CreateFirmwareDownloadToken(token string, firmwareImageID, deviceID int, expiresAt time.Time) (types.FirmwareDownloadToken, error)
	GetFirmwareDownloadToken(token string) (types.FirmwareDownloadToken, error)
	DeleteFirmwareDownloadToken(token string) error
	DeleteExpiredFirmwareDownloadTokens(cutoff time.Time) (int64, error)
}

type DefaultFirmwareImageStore struct {
	DB *gorm.DB
}

func (s *DefaultFirmwareImageStore) CreateFirmwareImage(img types.FirmwareImage) (types.FirmwareImage, error) {
	if err := s.DB.Create(&img).Error; err != nil {
		return types.FirmwareImage{}, err
	}
	return img, nil
}

func (s *DefaultFirmwareImageStore) GetFirmwareImageByID(id int) (types.FirmwareImage, error) {
	var img types.FirmwareImage
	if err := s.DB.Where("id = ?", id).First(&img).Error; err != nil {
		return img, translateNotFound(err)
	}
	return img, nil
}

// GetFirmwareImageByModelVersionSource returns the first cached image for the
// given model+version+source, or ErrNotFound - lets the firmware-selector
// refuse a redundant re-fetch of an already-cached official release.
func (s *DefaultFirmwareImageStore) GetFirmwareImageByModelVersionSource(model, version, source string) (types.FirmwareImage, error) {
	var img types.FirmwareImage
	if err := s.DB.Where("model = ? AND version = ? AND source = ?", model, version, source).First(&img).Error; err != nil {
		return img, translateNotFound(err)
	}
	return img, nil
}

// ListFirmwareImages returns every cached image, newest first.
func (s *DefaultFirmwareImageStore) ListFirmwareImages() ([]types.FirmwareImage, error) {
	var imgs []types.FirmwareImage
	if err := s.DB.Order("id DESC").Find(&imgs).Error; err != nil {
		return nil, err
	}
	return imgs, nil
}

// ListFirmwareImagesByModel returns every cached image for one model, newest
// first. Duplicates (same model+version) are kept on purpose for now.
func (s *DefaultFirmwareImageStore) ListFirmwareImagesByModel(model string) ([]types.FirmwareImage, error) {
	var imgs []types.FirmwareImage
	if err := s.DB.Where("model = ?", model).Order("id DESC").Find(&imgs).Error; err != nil {
		return nil, err
	}
	return imgs, nil
}

func (s *DefaultFirmwareImageStore) DeleteFirmwareImage(id int) error {
	res := s.DB.Delete(&types.FirmwareImage{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

func (s *DefaultFirmwareImageStore) CreateFirmwareDownloadToken(token string, firmwareImageID, deviceID int, expiresAt time.Time) (types.FirmwareDownloadToken, error) {
	if len(token) < minFirmwareDownloadTokenLen {
		return types.FirmwareDownloadToken{}, fmt.Errorf("db: firmware download token is too short (%d chars, want >= %d)", len(token), minFirmwareDownloadTokenLen)
	}
	t := types.FirmwareDownloadToken{
		Token:           token,
		FirmwareImageID: firmwareImageID,
		DeviceID:        deviceID,
		ExpiresAt:       expiresAt,
	}
	if err := s.DB.Create(&t).Error; err != nil {
		return types.FirmwareDownloadToken{}, err
	}
	return t, nil
}

func (s *DefaultFirmwareImageStore) GetFirmwareDownloadToken(token string) (types.FirmwareDownloadToken, error) {
	var t types.FirmwareDownloadToken
	if err := s.DB.Where("token = ?", token).First(&t).Error; err != nil {
		return t, translateNotFound(err)
	}
	return t, nil
}

// DeleteFirmwareDownloadToken removes a token, failing (ErrNotFound) if it
// was already deleted - the single-use claim. Expiry is checked by the caller.
func (s *DefaultFirmwareImageStore) DeleteFirmwareDownloadToken(token string) error {
	res := s.DB.Delete(&types.FirmwareDownloadToken{}, "token = ?", token)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// DeleteExpiredFirmwareDownloadTokens purges tokens whose expiry passed -
// normally deleted on use, so only abandoned ones accumulate. Backs
// internal/cleanup's firmware-download-token job.
func (s *DefaultFirmwareImageStore) DeleteExpiredFirmwareDownloadTokens(cutoff time.Time) (int64, error) {
	res := s.DB.Where("expires_at < ?", cutoff).Delete(&types.FirmwareDownloadToken{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
