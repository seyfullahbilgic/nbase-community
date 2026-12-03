<img src="docs/assets/nbase-wordmark.png" alt="nBase Community" width="240">

# nBase Community

nBase Community is a self-hosted Go control plane for managing organizations, projects and PostgreSQL-backed applications. This source preview targets development and evaluation on a dedicated host.

## Core features

- Go API and browser dashboard for project management.
- Per-project PostgreSQL databases and roles, scoped access and credential rotation.
- Opt-in Docker worker with container lifecycle management, monitoring and demo application deployment.
- Project gateway, reverse proxy, Unix socket relay and bounded recovery controls.
- Health and readiness endpoints, authenticated project metrics and audit events.
- Docker Compose deployment and an API-only Helm chart.

## Experimental features

The upstream Supabase provisioner, including Supavisor, is available behind opt-in flags. The upstream integration has an independent [experimental workflow](.github/workflows/supabase-stage2.yml). Full Supabase runtime and SDK acceptance remain open. The Core deployment uses two PostgreSQL services and runs independently of that provisioner.

## In development

Prometheus scrape compatibility, Kubernetes tenant orchestration and full upstream Supabase validation are on the [roadmap](docs/roadmap.md).

## Quick Start

```sh
git clone https://github.com/seyfullahbilgic/nbase-community.git
cd nbase-community
umask 077
cp deploy/docker/.env.example deploy/docker/.env
```

In `deploy/docker/.env`, set `POSTGRES_PASSWORD`, `PROJECT_POSTGRES_PASSWORD` and `NBASE_API_KEY`. Generate a separate value for each with `openssl rand -hex 32`.

```sh
docker compose --env-file deploy/docker/.env -f deploy/docker/compose.yaml up -d --build
curl -fsS http://127.0.0.1:8080/readyz
```

Open the dashboard at `http://127.0.0.1:8080/`. See [Installation](docs/installation.md) for optional Core features, cleanup and Kubernetes.

## Documentation

- [Architecture](docs/architecture.md), [Configuration](docs/configuration.md) and [Observability](docs/observability.md)
- [Security](docs/security.md), [Security reporting](SECURITY.md) and [Troubleshooting](docs/troubleshooting.md)
- [Development](docs/development.md) and [Contributing](CONTRIBUTING.md)

## License

Original nBase Community material is licensed under the [Apache License 2.0](LICENSE). [Third-party terms and notices](THIRD_PARTY_LICENSES.md) apply to included upstream material. The first release is planned as a source-only prerelease, `v0.1.0-alpha.1`.
