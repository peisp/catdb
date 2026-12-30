package backup

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"catdb/internal/dbdriver"
)

func (m *Manager) monitor(ctx context.Context, drv dbdriver.BackupProvider, c dbdriver.Connection) func() {
	sampler, ok := drv.(dbdriver.BackupMonitor)
	if !ok {
		return func() {}
	}
	job := ctx.Value(jobKey{}).(*runningJob)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		var prev map[string]dbdriver.BackupMetric
		for {
			sample, stop := context.WithTimeout(ctx, 3*time.Second)
			values, e := sampler.BackupCounters(sample, c)
			stop()
			var fields []string
			for k, metric := range values {
				n := metric.Value
				if metric.Gauge {
					fields = append(fields, fmt.Sprintf("%s %d", k, n))
				} else if old, ok := prev[k]; ok && n >= old.Value {
					fields = append(fields, fmt.Sprintf("Δ%s %d", k, n-old.Value))
				}
			}
			sort.Strings(fields)
			prev = values
			m.mu.Lock()
			job.metrics = strings.Join(fields, " · ")
			if e != nil || len(values) == 0 {
				job.metrics = strings.TrimSpace(job.metrics + " N/A")
			}
			m.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done; m.mu.Lock(); job.metrics = ""; m.mu.Unlock() }
}
