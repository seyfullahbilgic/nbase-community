# Observability

| Surface | Use |
| --- | --- |
| `GET /healthz` | API liveness |
| `GET /readyz` | API and metadata database readiness |
| `GET /v1/projects/{id}/metrics/history` | Authorized project metric history |
| `GET /v1/projects/{id}/proxy/metrics` | Authorized Core proxy metrics |
| Helm readiness and liveness probes | Kubernetes workload health |

The dashboard surfaces project and container health. Use the authenticated Core proxy diagnostics to investigate Gateway and Relay routing. The project metrics endpoints serve application data. A Prometheus scrape endpoint is pending validation.

The platform can collect redacted Docker logs when explicitly enabled. See [the Ubuntu platform guide](ubuntu-cloud-platform.md) for log collection and alerts. Keep logs and audit records restricted to authorized operators. Follow [Troubleshooting](troubleshooting.md) before sharing diagnostics.
