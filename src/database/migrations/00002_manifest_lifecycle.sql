-- +goose Up
-- Content versions are immutable. Every state change also advances revision,
-- including pause/resume cycles that keep the same content version.
ALTER TABLE manifests ADD COLUMN revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0);
ALTER TABLE manifest_versions ADD COLUMN name TEXT;
ALTER TABLE probe_runs ADD COLUMN manifest_revision INTEGER NOT NULL DEFAULT 1 CHECK(manifest_revision > 0);
CREATE INDEX ix_manifest_probes_page ON probe_runs(manifest_id, started_at DESC, id DESC);
CREATE INDEX ix_periodic_revision ON probe_runs(manifest_id, manifest_revision, finished_at)
    WHERE purpose='Periodic';

-- Replay the original receipt even after the manifest has been edited or removed.
CREATE TABLE manifest_operations (
    request_id TEXT NOT NULL PRIMARY KEY,
    manifest_id TEXT NOT NULL REFERENCES manifests(id),
    operation TEXT NOT NULL CHECK(operation IN ('activate','pause','resume','delete')),
    version INTEGER NOT NULL,
    expected_revision INTEGER NOT NULL CHECK(expected_revision > 0),
    probe_id TEXT REFERENCES probe_runs(id),
    receipt_json TEXT NOT NULL CHECK(json_valid(receipt_json)),
    created_at INTEGER NOT NULL,
    FOREIGN KEY(manifest_id,version) REFERENCES manifest_versions(manifest_id,version)
);
