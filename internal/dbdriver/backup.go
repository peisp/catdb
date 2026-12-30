package dbdriver

import (
	"context"
	"io"

	"catdb/internal/core/backup/archive"
)

// BackupProvider is optional. Each operation owns a dedicated connection.
type BackupProvider interface {
	BackupDriver() string
	BackupIdentity(context.Context, Connection) (string, error)
	Backup(context.Context, Connection, string, bool, *archive.Writer, BackupProgress) error
	PreflightRestore(context.Context, Connection, *archive.Reader, RestoreOptions) (RestorePlan, error)
	Restore(context.Context, Connection, *archive.Reader, RestoreOptions, RestorePlan, BackupProgress) error
	ExportSQL(context.Context, *archive.Reader, RestoreOptions, io.Writer, BackupProgress) error
}
type BackupProgress func(phase string, objects, rows, bytes int64) error
type RestoreOptions struct {
	External                                    bool
	Database, Mode                              string
	All, Overwrite, SkipSafety, ReplaceDatabase bool
	IDs                                         []uint64
}
type RestorePlan struct {
	Connection, Server, Version, Database, Hash, Token string
	ForeignKeys                                        [][2]string
	Create, Remove                                     []string
}

// BackupMonitor samples server counters on a different physical connection.
type BackupMonitor interface {
	BackupCounters(context.Context, Connection) (map[string]BackupMetric, error)
}

type BackupMetric struct {
	Value int64
	Gauge bool
}
