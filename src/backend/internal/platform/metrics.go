package platform

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Counters are reconstructed from persistent drift counts, including closed
// incidents. A restart must not make a long-lived node lose all its history.
func (s *Store) Metrics(ctx context.Context) (string, error) {
	rows, err := s.QueryContext(ctx, `SELECT n.id,n.health_status='Online' AND n.host_key_mismatch=0,n.host_key_mismatch,
 coalesce((SELECT sum(drift_count) FROM incidents WHERE node_id=n.id),0),
 coalesce((SELECT finished_at-started_at FROM probe_runs WHERE node_id=n.id AND finished_at IS NOT NULL ORDER BY finished_at DESC LIMIT 1),0)
 FROM nodes n WHERE n.removed_at IS NULL ORDER BY n.id`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	type node struct {
		id                          string
		online, mismatch, drift, ms int64
	}
	var ns []node
	for rows.Next() {
		var n node
		if err = rows.Scan(&n.id, &n.online, &n.mismatch, &n.drift, &n.ms); err != nil {
			return "", err
		}
		ns = append(ns, n)
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	var pending int64
	if err = s.QueryRowContext(ctx, "SELECT count(*) FROM incidents WHERE status='PendingApproval'").Scan(&pending); err != nil {
		return "", err
	}
	var b strings.Builder
	for _, metric := range []struct {
		name, kind string
		val        func(node) any
	}{
		{"node_online", "gauge", func(n node) any { return n.online }},
		{"node_probe_duration_seconds", "gauge", func(n node) any { return float64(n.ms) / 1000 }},
		{"node_drift", "counter", func(n node) any { return n.drift }},
		{"node_ssh_host_key_mismatch", "gauge", func(n node) any { return n.mismatch }},
	} {
		fmt.Fprintf(&b, "# TYPE %s %s\n", metric.name, metric.kind)
		key := metric.name
		if metric.kind == "counter" {
			key += "_total"
		}
		for _, n := range ns {
			fmt.Fprintf(&b, "%s{node_id=%q} %v\n", key, n.id, metric.val(n))
		}
	}
	fmt.Fprintf(&b, "# TYPE pending_approval_incidents gauge\npending_approval_incidents %d\n", pending)
	fmt.Fprintf(&b, "# TYPE llm_request_duration_seconds gauge\nllm_request_duration_seconds %g\n# EOF\n", time.Duration(s.lastLLM.Load()).Seconds())
	return b.String(), nil
}
