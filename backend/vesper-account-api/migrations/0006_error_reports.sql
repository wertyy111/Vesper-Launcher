CREATE TABLE IF NOT EXISTS error_reports (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  report_id TEXT NOT NULL UNIQUE,
  created_at_utc TEXT NOT NULL,
  app_version TEXT NOT NULL,
  os TEXT NOT NULL,
  arch TEXT NOT NULL,
  username TEXT,
  section TEXT,
  action TEXT,
  source TEXT NOT NULL,
  severity TEXT NOT NULL,
  message TEXT NOT NULL,
  stack TEXT,
  breadcrumbs_json TEXT,
  context_json TEXT
);

CREATE INDEX IF NOT EXISTS idx_error_reports_created_at
  ON error_reports(created_at_utc DESC);
