package services

import (
	"catdb/internal/core/backup"
	"catdb/internal/core/session"
	"catdb/internal/storage"
)

type BackupRequest = backup.Request
type BackupService struct{ *backup.Manager }

func NewBackupService(store *storage.Store, sessions *session.Manager) *BackupService {
	return &BackupService{backup.New(store, sessions)}
}
func (s *BackupService) Supported(driver string) bool { return backup.Supported(driver) }
