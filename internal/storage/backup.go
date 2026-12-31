package storage

import (
	"context"
	"encoding/json"
	"time"
)

var backupSchema = []string{
	`CREATE TABLE IF NOT EXISTS backup_ignored(path TEXT PRIMARY KEY)`,
	`CREATE TABLE IF NOT EXISTS backup_storage_roots(id TEXT PRIMARY KEY,name TEXT,path TEXT UNIQUE,is_default INTEGER,created_at INTEGER)`,
	`CREATE TABLE IF NOT EXISTS backup_records(id TEXT PRIMARY KEY,name TEXT,driver TEXT,engine TEXT DEFAULT 'native',connection_id TEXT,connection_name TEXT,database_name TEXT,server_version TEXT,format_version INTEGER DEFAULT 1,row_codec_version INTEGER DEFAULT 1,storage_root_id TEXT,artifact_path TEXT UNIQUE,file_size INTEGER,sha256 TEXT,consistency_level TEXT,object_count INTEGER,row_count INTEGER,status TEXT,metadata_json TEXT,created_at INTEGER,completed_at INTEGER,imported INTEGER)`,
	`CREATE TABLE IF NOT EXISTS backup_jobs(id TEXT PRIMARY KEY,backup_id TEXT,job_type TEXT,status TEXT,phase TEXT,target_connection_id TEXT,target_database TEXT,safety_backup_id TEXT,processed_objects INTEGER,processed_rows INTEGER,processed_bytes INTEGER,plan_json TEXT,result_json TEXT,error_code TEXT,error_message TEXT,started_at INTEGER,finished_at INTEGER)`,
}

// BackupMetadata is the local archive index. Older records omit per-object row counts.
type BackupMetadata struct {
	Objects, Mixed []string
	Rows           []int64
}

type BackupRecord struct {
	ID, Name, Driver, Connection, ConnectionName, Database, Version, Root, Path, Hash, Consistency, Status, Metadata string
	Size, Objects, Rows, Created                                                                                     int64
	Imported                                                                                                         bool
}

type BackupJob struct {
	ID, BackupID, Kind, Status, Phase, Connection, Database, Safety, Plan, Result, Code, Message string
	Objects, Rows, Bytes, Started, Finished                                                      int64
}

func (s *Store) InsertBackup(ctx context.Context, b BackupRecord, def bool) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, e = tx.ExecContext(ctx, "INSERT OR IGNORE INTO backup_storage_roots VALUES(?,?,?,?,?)", b.Root, b.Root, b.Root, def, b.Created)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO backup_records(id,name,driver,connection_id,connection_name,database_name,server_version,storage_root_id,artifact_path,file_size,sha256,consistency_level,object_count,row_count,status,metadata_json,created_at,imported) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, b.ID, b.Name, b.Driver, b.Connection, b.ConnectionName, b.Database, b.Version, b.Root, b.Path, b.Size, b.Hash, b.Consistency, b.Objects, b.Rows, "creating", b.Metadata, b.Created, b.Imported)
	if e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM backup_ignored WHERE path=?", b.Path); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) BackupRecords(ctx context.Context) ([]BackupRecord, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,name,driver,connection_id,connection_name,database_name,server_version,storage_root_id,artifact_path,file_size,sha256,consistency_level,object_count,row_count,status,metadata_json,created_at,imported FROM backup_records ORDER BY created_at DESC`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var list []BackupRecord
	for rows.Next() {
		var b BackupRecord
		if e = rows.Scan(&b.ID, &b.Name, &b.Driver, &b.Connection, &b.ConnectionName, &b.Database, &b.Version, &b.Root, &b.Path, &b.Size, &b.Hash, &b.Consistency, &b.Objects, &b.Rows, &b.Status, &b.Metadata, &b.Created, &b.Imported); e != nil {
			return nil, e
		}
		list = append(list, b)
	}
	return list, rows.Err()
}
func (s *Store) UpdateBackup(ctx context.Context, b BackupRecord) error {
	_, e := s.db.ExecContext(ctx, "UPDATE backup_records SET name=?,artifact_path=?,status=?,metadata_json=?,completed_at=COALESCE(completed_at,?) WHERE id=?", b.Name, b.Path, b.Status, b.Metadata, time.Now().Unix(), b.ID)
	return e
}
func (s *Store) ForgetBackup(ctx context.Context, id string) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "INSERT OR IGNORE INTO backup_ignored SELECT artifact_path FROM backup_records WHERE id=?", id); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM backup_records WHERE id=?", id); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) SaveBackupJob(ctx context.Context, j BackupJob) error {
	_, e := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO backup_jobs VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, j.ID, j.BackupID, j.Kind, j.Status, j.Phase, j.Connection, j.Database, j.Safety, j.Objects, j.Rows, j.Bytes, j.Plan, j.Result, j.Code, j.Message, j.Started, j.Finished)
	return e
}
func (s *Store) InterruptBackups(ctx context.Context) error {
	_, e := s.db.ExecContext(ctx, "UPDATE backup_jobs SET status='interrupted',finished_at=? WHERE status IN ('queued','preflight','running','finalizing')", time.Now().Unix())
	return e
}
func (s *Store) BackupJobs(ctx context.Context) ([]BackupJob, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,backup_id,job_type,status,phase,target_connection_id,target_database,safety_backup_id,processed_objects,processed_rows,processed_bytes,plan_json,result_json,error_code,error_message,started_at,finished_at FROM backup_jobs ORDER BY started_at DESC,rowid DESC LIMIT 100`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []BackupJob
	for rows.Next() {
		var j BackupJob
		if e = rows.Scan(&j.ID, &j.BackupID, &j.Kind, &j.Status, &j.Phase, &j.Connection, &j.Database, &j.Safety, &j.Objects, &j.Rows, &j.Bytes, &j.Plan, &j.Result, &j.Code, &j.Message, &j.Started, &j.Finished); e != nil {
			return nil, e
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (j *BackupJob) AppendResult(action string) {
	var actions []string
	_ = json.Unmarshal([]byte(j.Result), &actions)
	b, _ := json.Marshal(append(actions, action))
	j.Result = string(b)
}

func (s *Store) BackupLocations(ctx context.Context) (roots []string, ignored map[string]bool, err error) {
	rows, e := s.db.QueryContext(ctx, "SELECT path,0 FROM backup_storage_roots UNION ALL SELECT path,1 FROM backup_ignored")
	if e != nil {
		return nil, nil, e
	}
	defer rows.Close()
	ignored = map[string]bool{}
	for rows.Next() {
		var path string
		var skip bool
		if e = rows.Scan(&path, &skip); e != nil {
			return nil, nil, e
		}
		if skip {
			ignored[path] = true
		} else {
			roots = append(roots, path)
		}
	}
	return roots, ignored, rows.Err()
}
