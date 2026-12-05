<img src="docs/assets/nbase-wordmark.png" alt="nBase Community" width="240">

# nBase Community

[![CI](https://github.com/seyfullahbilgic/nbase-community/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/seyfullahbilgic/nbase-community/actions/workflows/ci.yml)
[![Core Backend](https://github.com/seyfullahbilgic/nbase-community/actions/workflows/core-backend.yml/badge.svg?branch=main)](https://github.com/seyfullahbilgic/nbase-community/actions/workflows/core-backend.yml)
[![Security](https://github.com/seyfullahbilgic/nbase-community/actions/workflows/security.yml/badge.svg?branch=main)](https://github.com/seyfullahbilgic/nbase-community/actions/workflows/security.yml)
[![License](https://img.shields.io/github/license/seyfullahbilgic/nbase-community)](LICENSE)
[![Release](https://img.shields.io/github/v/release/seyfullahbilgic/nbase-community?include_prereleases)](https://github.com/seyfullahbilgic/nbase-community/releases/tag/v0.1.0-alpha.1)

nBase Community is a self-hosted control plane for managing organizations, projects, and PostgreSQL-backed applications through a Go API and a JavaScript browser dashboard.

**Release status.** [`v0.1.0-alpha.1`](https://github.com/seyfullahbilgic/nbase-community/releases/tag/v0.1.0-alpha.1) is a source-only alpha for development and evaluation on a dedicated host.

## Features

| Area | What you can do |
| --- | --- |
| Project administration | Manage organizations and projects through the web dashboard or Go API. |
| PostgreSQL isolation | Provision per-project databases and roles, scope access, and rotate credentials. |
| Docker workloads | Enable the optional worker to manage container lifecycles, monitor workloads, and deploy demo applications. |
| Application routing | Route project traffic through a reverse proxy, project gateway, and Unix socket relay. |
| Operations | Check health and readiness and access authenticated project metrics and audit events. |
| Deployment | Run the Core stack with Docker Compose or deploy the API with Helm and an existing PostgreSQL service. |

## Dashboard

These screenshots show a local demo organization with sample projects.

![Dashboard showing a demo organization and its projects](docs/assets/dashboard-projects.png)

![Project overview for a demo Core project](docs/assets/dashboard-project-overview.png)

## Architecture

```mermaid
flowchart LR
    Operator["Operator browser or API client"]

    subgraph Control["Control plane"]
        API["Go API and web dashboard"]
        Metadata[("Metadata PostgreSQL")]
        API --> Metadata
    end

    subgraph Projects["Core project services"]
        ProjectDB[("Project PostgreSQL")]
        Worker["Optional Docker worker"]
        Relay["Project relay"]
        Gateway["Project gateway / reverse proxy"]
        App["Project application"]
        Worker -->|manages containers| App
        Relay -->|Unix socket| Gateway
        Gateway --> App
    end

    Operator --> API
    API -->|provisions databases and roles| ProjectDB
    API -->|runtime operations| Worker
    API -->|relays project traffic| Relay
    API -. optional .-> Provisioner["Experimental Supabase provisioner"]
    Provisioner -.-> Supabase["Per-project Supabase stack"]
```

## Quick Start

### Docker Compose

You need Git, Docker with Compose v2, OpenSSL, and curl. The default stack starts the API and two PostgreSQL services. The dashboard is exposed on loopback.

```sh
git clone https://github.com/seyfullahbilgic/nbase-community.git
cd nbase-community

(
  umask 077
  set -C
  for var in POSTGRES_PASSWORD PROJECT_POSTGRES_PASSWORD NBASE_API_KEY; do
    printf '%s=%s\n' "$var" "$(openssl rand -hex 32)"
  done > deploy/docker/.env
)

docker compose --env-file deploy/docker/.env -f deploy/docker/compose.yaml up -d --build --wait
curl -fsS http://127.0.0.1:8080/readyz
```

Open the dashboard at `http://127.0.0.1:8080/`. Under **Operatör erişimi** (Operator access), sign in with the `NBASE_API_KEY` from the local environment file. Create an organization, then create a project with the **nBase Core** backend. Select **Provision** to create its database and role. Store the generated credentials securely. See [Installation](docs/installation.md) for cleanup and optional profiles.

### Kubernetes with Helm

The Helm chart deploys the API and its internal Service. You need a Kubernetes cluster, Helm, kubectl, and a reachable PostgreSQL instance. The database role must be able to run the API's metadata migrations.

1. Build the image with `docker build -t nbase-api:local ./apps/api` and load it into your local cluster. For a registry-backed cluster, push the image to your registry and use its repository and tag below.
2. Create the `nbase` namespace. In that namespace, create a Secret named `nbase-api-secrets` containing `DATABASE_URL` and `NBASE_API_KEY`. Keep the values out of your Helm values file and Git.

```sh
helm upgrade --install nbase deploy/helm/nbase -n nbase \
  --set image.repository=nbase-api --set image.tag=local --wait
kubectl -n nbase port-forward service/nbase-api 8080:8080
```

Open the forwarded dashboard at `http://127.0.0.1:8080/`. See [Installation](docs/installation.md) for deployment details.

## Experimental features

Upstream Supabase provisioning, including Supavisor, is opt-in and has a [manually dispatched Stage 2 workflow](https://github.com/seyfullahbilgic/nbase-community/actions/workflows/supabase-stage2.yml). Full runtime and SDK acceptance are in progress. The [roadmap](docs/roadmap.md) tracks Kubernetes tenant orchestration and Prometheus scrape compatibility.

## Documentation

- [Architecture](docs/architecture.md), [Configuration](docs/configuration.md), and [Observability](docs/observability.md)
- [Security](docs/security.md), [Security reporting](SECURITY.md), and [Troubleshooting](docs/troubleshooting.md)
- [Development](docs/development.md) and [Contributing](CONTRIBUTING.md)

## License

Original nBase Community material is available under the [Apache License 2.0](LICENSE). Included upstream material is covered by the [third-party license notices](THIRD_PARTY_LICENSES.md).
