# Architecture

nBase Community separates project administration from project workloads. The Go API serves the dashboard and stores control-plane metadata in PostgreSQL. A separate PostgreSQL instance hosts Core project databases and roles. Docker runtime operations go through an optional worker. Application routing can use a project gateway and Unix socket relay.

```mermaid
flowchart LR
    Browser[Dashboard or API client] --> API[Go control plane]
    API --> Metadata[(Metadata PostgreSQL)]
    API --> CoreDB[(Core project PostgreSQL)]
    API --> Worker[Optional Docker worker]
    API --> Relay[Project Relay]
    Relay -->|Unix socket| Gateway[Project gateway]
    Gateway --> App[Core demo application]
    API -. optional .-> Provisioner[Experimental Supabase provisioner]
    Provisioner -.-> Stack[Per-project upstream Supabase stack]
```

The API-only Helm chart connects to an operator-provided PostgreSQL instance. Docker workload provisioning remains on a dedicated Docker host. Review [Security](security.md) before enabling the worker or provisioner.
