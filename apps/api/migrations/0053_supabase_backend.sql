-- Existing projects keep their original Core database and auth behavior.
ALTER TABLE projects ADD COLUMN backend text NOT NULL DEFAULT 'core'
 CHECK (backend IN ('core','supabase'));
