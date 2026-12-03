ALTER TABLE projects ADD COLUMN IF NOT EXISTS database_name text;
ALTER TABLE projects ADD COLUMN IF NOT EXISTS provisioned_at timestamptz;
ALTER TABLE projects ADD CONSTRAINT projects_database_name_unique UNIQUE (database_name);
