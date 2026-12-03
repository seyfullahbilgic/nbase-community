# nBase Control Plane API (Phase 2)

The API requires `X-API-Key` for all `/v1` endpoints. This is a temporary single-admin bootstrap mechanism; not multi-tenant production authentication.

## Local startup

```sh
cd deploy/docker
# Add NBASE_API_KEY (at least 32 characters) to your existing .env
# Generate using: openssl rand -hex 32
docker compose up --build -d
curl http://localhost:8080/readyz
```

## Create organization

```sh
curl -X POST http://localhost:8080/v1/organizations -H "X-API-Key: $NBASE_API_KEY" -H "Content-Type: application/json" -d '{"name":"Demo Org"}'
```

## Create project

Use the returned organization UUID:

```sh
curl -X POST http://localhost:8080/v1/projects -H "X-API-Key: $NBASE_API_KEY" -H "Content-Type: application/json" -d '{"organization_id":"YOUR-ORG-UUID","name":"demo","runtime":"docker"}'
```

`GET /v1/organizations` lists organizations. `GET /v1/projects?organization_id=UUID` lists projects.

**Limitations:** project creation only saves metadata; it does not deploy Supabase. Schema is bootstrapped on startup and will be replaced by versioned migrations. Kubernetes chart needs DATABASE_URL and NBASE_API_KEY configuration before deploying this version.
