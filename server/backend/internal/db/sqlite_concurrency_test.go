package db

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	glebarezsqlite "github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"controller/internal/types"
)

// hammer runs concurrent writers (a plain insert and a read-then-write
// transaction, the shapes the MQTT handlers produce) against one file DB
// and returns every error seen.
func hammer(t *testing.T, dsn string) []error {
	t.Helper()
	gormDB, err := gorm.Open(glebarezsqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := gormDB.AutoMigrate(&types.Group{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	var (
		mu   sync.Mutex
		errs []error
		wg   sync.WaitGroup
	)
	record := func(err error) {
		if err != nil {
			mu.Lock()
			errs = append(errs, err)
			mu.Unlock()
		}
	}
	for w := 0; w < 16; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				name := fmt.Sprintf("g-%d-%d", w, i)
				if i%2 == 0 {
					record(gormDB.Create(&types.Group{PrettyName: name}).Error)
					continue
				}
				record(gormDB.Transaction(func(tx *gorm.DB) error {
					var n int64
					if err := tx.Model(&types.Group{}).Count(&n).Error; err != nil {
						return err
					}
					return tx.Create(&types.Group{PrettyName: name}).Error
				}))
			}
		}(w)
	}
	wg.Wait()
	return errs
}

func TestSQLiteDSNSurvivesConcurrentWriters(t *testing.T) {
	dsn := SQLiteDSN(filepath.Join(t.TempDir(), "c.db"))
	if errs := hammer(t, dsn); len(errs) > 0 {
		t.Fatalf("%d errors under concurrent writes, first: %v", len(errs), errs[0])
	}
}
