# Development

Install Go 1.27.4, Node.js 22, Python 3 and Docker with Compose. Each Go application under `apps/` has its own module. The dashboard ships as browser JavaScript embedded in the API.

```sh
bash deploy/docker/test-core-bundle.sh --unit
bash deploy/docker/test-supabase-stage2.sh --unit
```

Run Core `--ubuntu` and Supabase Stage 2 `--integration` on a disposable Docker host. These modes start PostgreSQL and temporary containers or stacks. They generate their own test credentials and remove temporary deployment resources when the checks exit.

Use a fresh checkout for deployment smoke tests. Review [Installation](installation.md) and [Contributing](../CONTRIBUTING.md).

The Supabase integration workflow is manually dispatched and experimental. Core Backend, CI and Security run on changes to the Community branch.
