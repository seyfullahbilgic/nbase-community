# Troubleshooting

1. Check `/healthz` and `/readyz`. A readiness failure can indicate a metadata database connection or startup problem.
2. Inspect project-scoped Compose service status and recent logs. Redact sensitive values before sharing a report.
3. For a missing Studio route, follow [Studio troubleshooting](studio-stack-troubleshooting.md).
4. For routing problems, inspect the authorized proxy history and verify the project Relay and Gateway use the configured project network. See [architecture](architecture.md) and [container lifecycle](container-lifecycle.md).
5. For Helm startup failures, check the pod events, image access and Secret references in the release namespace.
