# Security

The operator API key grants administrative access. Platform user sessions, MFA, organization membership and scoped tokens provide distinct access paths. Review project roles before granting access and keep Supabase service role credentials on trusted backends.

Base Compose binds the API to loopback. Internet-facing deployments require TLS and a reviewed edge configuration. Keep unsafe SQL, IP access and project egress disabled for evaluations unless the scenario explicitly requires them. The Docker socket gives the worker and provisioner control of the host daemon. Place those components on a dedicated host.

Core and Supabase use independent credentials and data planes. Refer to [Core credential rotation](credential-rotation.md) and [Supabase provisioning](supabase-stage-2.md) for operational details. Rotation of signing or encryption material requires a plan for existing sessions and encrypted data.

Report security issues through the process in [SECURITY.md](../SECURITY.md).

## Static analysis notes

- Core SQL queries validate and quote identifiers and bind row values as SQL arguments. Gosec flags the dynamic statement at the query call site even though SQL fragments and bound values are built separately.
- Worker Docker requests use a fixed Unix socket transport. The API checks the worker destination, connects without an environment proxy and refuses to follow redirects. The Docker socket remains a trusted host interface.
- The MFA implementation uses HMAC-SHA1 for TOTP compatibility. The finding applies to the hash choice inside HMAC. Verification requires a generated shared key and enforces the configured TOTP window.
- The CLI constrains function package reads to the chosen root, checks the opened file type and caps the bytes read.
- SMTP normalizes envelope addresses and checks message subjects before writing headers.
- The full Gosec v2.30.0 scan is recorded in [gosec-triage.tsv](security/gosec-triage.tsv). Its high findings were individually traced to their call sites. Filesystem findings are constrained by UUID validation, per-project locking, the private 0700 state root, symlink checks, package path validation, or signed and pinned manifests. Docker invocations pass an argument vector without a shell; actions and service names are selected from fixed code paths. The backup S3 endpoint is host-operator configuration and requires HTTPS by default. The experimental provisioner is disabled in the default Compose profile and retains the host Docker socket, so enable it only on a dedicated trusted host.
- Gosec also reports best-effort response writes, transport cleanup, metadata/lease updates, and cleanup calls. These do not make authentication or authorization decisions. Their remaining failure modes are truncated responses, stale monitoring/job status, delayed cleanup, or backup scheduling retries. The asynchronous operations deliberately outlive the initiating HTTP request and use bounded operation contexts.
- TOTP uses HMAC-SHA1 for interoperability. HTTPS cookies are HttpOnly and SameSite strict; `NBASE_INSECURE_HTTP=enabled` is a development-only override that disables the Secure flag and must not be used behind an Internet-facing listener. Backup import is intentionally streamed and capped at the supported archive maximum; the endpoint requires the internal provisioner token and project-scoped API authorization. This has a disk and slot exhaustion risk if an authorized control-plane credential is compromised.
- These static-analysis classifications are not a production security certification. Supabase Stage 2 and Supavisor end-to-end operation remain experimental and have not passed the project acceptance test.
