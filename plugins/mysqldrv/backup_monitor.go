package mysqldrv

import (
	"context"
	"errors"

	"catdb/internal/dbdriver"
)

func (Driver) BackupCounters(ctx context.Context, c dbdriver.Connection) (map[string]dbdriver.BackupMetric, error) {
	pool, ok := c.(*connection)
	if !ok {
		return nil, errors.New("monitor unavailable")
	}
	conn, e := pool.db.Conn(ctx)
	if e != nil {
		return nil, e
	}
	defer conn.Close()
	rows, e := conn.QueryContext(ctx, `SHOW GLOBAL STATUS WHERE Variable_name IN ('Threads_running','Innodb_buffer_pool_reads','Innodb_data_reads','Innodb_data_writes','Innodb_row_lock_waits')`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	metrics := map[string]dbdriver.BackupMetric{}
	for rows.Next() {
		var name string
		var n int64
		if e = rows.Scan(&name, &n); e != nil {
			return metrics, e
		}
		metrics[name] = dbdriver.BackupMetric{Value: n, Gauge: name == "Threads_running"}
	}
	if e = rows.Err(); e != nil {
		return metrics, e
	}
	var degraded error
	for name, q := range map[string]string{
		"trx_rseg_history_len":   "SELECT COUNT FROM information_schema.INNODB_METRICS WHERE NAME='trx_rseg_history_len' AND STATUS='enabled'",
		"innodb_trx":             "SELECT COUNT(*) FROM information_schema.INNODB_TRX",
		"metadata_locks_pending": "SELECT COUNT(*) FROM performance_schema.metadata_locks WHERE LOCK_STATUS='PENDING'",
	} {
		var v int64
		if err := conn.QueryRowContext(ctx, q).Scan(&v); err != nil {
			degraded = err
			continue
		}
		metrics[name] = dbdriver.BackupMetric{Value: v, Gauge: true}
	}
	return metrics, degraded
}
