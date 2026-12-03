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
- HTTP response body close findings in the worker and gateway describe transport cleanup after response processing. Filesystem, process and other error-handling findings still require review, especially in the experimental provisioner. The source preview has no production security attestation.
