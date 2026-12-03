# nBase schema migrations

On startup, the API applies numbered SQL migrations in a single PostgreSQL transaction. It uses a transaction-scoped advisory lock to serialize multiple replicas. Applied versions are tracked in `schema_migrations`.

Migration `001_initial.sql` uses `CREATE TABLE IF NOT EXISTS` to preserve Phase 2 organizations and projects when upgrading an existing Docker installation. No volume removal is needed.

## Rules
- Never edit an applied migration; add `002_description.sql`, `003_...`, etc.
- Back up the PostgreSQL volume before schema upgrades.
- Schema migration is distinct from provisioning Docker/Kubernetes project resources.
- For production, add schema checksums, rollback/repair strategy and integration tests against PostgreSQL.
