CREATE TABLE IF NOT EXISTS gather_migrations(version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS gather_state(id integer PRIMARY KEY CHECK(id=1), data jsonb NOT NULL, updated_at timestamptz NOT NULL DEFAULT now());
INSERT INTO gather_migrations(version) VALUES(1) ON CONFLICT DO NOTHING;
