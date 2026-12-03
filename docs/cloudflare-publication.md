# Publish nBase through Cloudflare Tunnel

> Experimental Supabase path. Full upstream runtime acceptance is pending. Use an isolated evaluation host.


A Cloudflare Tunnel can terminate HTTPS for the Console, Studio and Data API while the nBase origin stays on its local Docker networks. Use separate HTTPS origins for Studio and the Data API.

## Example deployment

| Surface | Example origin |
| --- | --- |
| Console | `https://console.example.com/console` |
| Studio | `https://studio.example.com` |
| Data API | `https://data.example.com` |

Create the connector token outside the checkout in a file with mode 0600. Match its owner to the connector's runtime user.

```dotenv
NBASE_PUBLIC_ORIGIN=https://console.example.com
NBASE_CONSOLE_PATH=/console
NBASE_STUDIO_ORIGIN=https://studio.example.com
NBASE_DATA_ORIGIN=https://data.example.com
NBASE_INSECURE_HTTP=disabled
NBASE_IP_ACCESS=enabled
NBASE_EDGE_ENABLED=disabled
NBASE_TUNNEL_TOKEN_FILE=/etc/nbase/tunnel.token
```

Apply these settings while preserving the deployment's existing signing and encryption material. The Tunnel overlay uses the provisioner's local ingress. Start it with the base Compose configuration on a dedicated Docker host.

```sh
docker compose --env-file deploy/docker/.env \
  -f deploy/docker/compose.yaml -f deploy/docker/compose.cloudflare.yaml \
  --profile unsafe-supabase-provisioner --profile edge up -d --build
```

Configure Tunnel routes so Console accepts its configured prefix, Studio and Data API each map to their own origin, and unmatched routes return 404. Require user authentication on Console and Studio with Cloudflare Access. Keep the Data API usable by Supabase SDK clients and enforce upstream Auth and PostgreSQL RLS. See [the security guide](cloudflare-security.md).

Set the project's public URL, site URL and Auth redirect allowlist to the new deployment. Redeploy application clients with the new API origin and their existing project client keys. Check HTTPS, Dashboard login, scoped cookies, Studio launch, Data API access and Realtime before directing traffic to the new origin. Retain a private backup of the previous configuration for rollback.
