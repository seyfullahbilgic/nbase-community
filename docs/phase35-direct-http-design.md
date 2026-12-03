# Phase 35B: per-project Unix socket transport (opt-in foundation)

## Status

**Not deployed or cut over.** The existing project route still uses API -> Worker -> Docker exec -> project proxy -> app.

The project Go gateway now supports an **opt-in** Unix domain socket listener when `NBASE_GATEWAY_UNIX_SOCKET=enabled`. It listens on `/run/nbase-proxy/proxy.sock`, sets file mode 0600, and serves the same fixed-path bounded HTTP handler as the TCP listener. Without this flag it continues listening on TCP :8081 as before. The current image/deployment does not mount a socket directory or set the flag, so this change is inert.

## Proposed safe architecture

- Allocate **one Docker-managed volume per project**, mounted at `/run/nbase-proxy` in that project's proxy, and read/write only in a **dedicated project-specific relay**.
- Keep the project proxy attached only to its private internal project network. Keep API and Worker **off** tenant networks.
- The relay must be project-scoped and not share a network or socket volume with any other project. It must authenticate API requests and enforce a fixed project mapping. Do not publish the relay or proxy port.
- Access socket via HTTP over Unix domain socket using a bounded Go `net.Dialer` / `http.Transport` and a project-specific authorized relay; never use a user-supplied socket path.
- Avoid giving API or a general-purpose gateway direct access to every tenant socket volume: that would defeat isolation.
- Before routing cutover, validate volume ownership, socket permissions, relay identity, container labels, timeout, no-host-port guarantees, and cross-project access denial.
- Add integration tests for proxy missing, socket missing, unhealthy upstream, intentional stop, and multiple concurrent projects.
- Do not claim this eliminates Docker exec until the entire route is actually switched and tested.

## Current security notes

Unix socket permissions are 0600, and the parent directory must be provisioned as a dedicated private mount with ownership compatible with the non-root gateway UID 10001. The process removes an old socket at the fixed path before binding; the mount must not be shared with untrusted containers. A socket file alone is **not authentication**. This is a transport building block, not a complete multi-tenant authorization solution.
