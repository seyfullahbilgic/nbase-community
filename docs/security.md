# Security

The operator API key grants administrative access. Platform user sessions, MFA, organization membership and scoped tokens provide distinct access paths. Review project roles before granting access and keep Supabase service role credentials on trusted backends.

Base Compose binds the API to loopback. Internet-facing deployments require TLS and a reviewed edge configuration. Keep unsafe SQL, IP access and project egress disabled for evaluations unless the scenario explicitly requires them. The Docker socket gives the worker and provisioner control of the host daemon. Place those components on a dedicated host.

Core and Supabase use independent credentials and data planes. Refer to [Core credential rotation](credential-rotation.md) and [Supabase provisioning](supabase-stage-2.md) for operational details. Rotation of signing or encryption material requires a plan for existing sessions and encrypted data.

Report security issues through the process in [SECURITY.md](../SECURITY.md).
