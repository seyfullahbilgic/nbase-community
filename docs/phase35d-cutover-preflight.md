# Phase 35D — production relay cutover preflight

**Status: planning/preflight only. No production routing change.**

## Proven in Phase 35C
- A lab-only gateway and relay can serve the demo via a private Unix socket with a 200.
- Missing relay token returns 401.
- Existing /apps/{id}/ still serves the demo through Docker exec.

## Required before real project cutover
1. Locate and audit the existing Docker proxy creation, lifecycle, and routing paths; identify their ownership checks and rollback semantics.
2. Provision per-project socket volume with managed/project labels; non-root UID 10001 and 0700 parent directory.
3. Create a dedicated relay per project; only its own project socket volume may be mounted. Do not mount the Docker socket.
4. Define a secure API-to-relay transport and authentication model; no public relay ports or shared cross-tenant relay token.
5. Verify project ID, network, container and volume labels, and strict 1:1 ownership before sending traffic.
6. Preserve old proxy during rollout; use an explicit opt-in per-project routing switch, health check and rollback.
7. Run tests for invalid token, stopped proxy, missing socket, second project, and no cross-project access.
8. Only after tests, remove Docker exec from the data path.

## Lab correction
The lab now has its own Compose project name, `nbase-socket-lab`, to avoid orphan warnings against the production Compose project. The relay control network is a normal bridge because Docker did not publish the host loopback port from the internal bridge in the tested environment. **This is lab-only:** it does not authorize the same configuration in production.

## Current user test
Existing route: HTTP 200 with `X-Nbase-Route: dedicated-project-proxy`. No actual production direct-HTTP cutover has been implemented yet.
