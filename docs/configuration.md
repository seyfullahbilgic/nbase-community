# Configuration

Use [the Compose environment example](../deploy/docker/.env.example) as the variable reference. Restrict environment files to the service operator and store backups of encryption and signing keys securely. Use a separate set of credentials per deployment.

| Setting | Purpose |
| --- | --- |
| `POSTGRES_PASSWORD` | Control-plane database password |
| `PROJECT_POSTGRES_PASSWORD` | Core project provisioning role password |
| `NBASE_API_KEY` | Operator API access |
| `NBASE_CORE_BACKEND`, `NBASE_CORE_KEY` | Opt-in Core data APIs, signing and encryption |
| `NBASE_SUPABASE_STACKS`, `NBASE_PROVISIONER_TOKEN` | Enable and authenticate the Supabase provisioner |
| `NBASE_STACK_STATE_ROOT` | Private project state directory on the Docker host |
| `NBASE_PUBLIC_ORIGIN`, `NBASE_DATA_ORIGIN`, `NBASE_STUDIO_ORIGIN` | Platform browser and routing origins |

See [credential rotation](credential-rotation.md) for Core database passwords and [Supabase Stage 2](supabase-stage-2.md) for project stack configuration.
