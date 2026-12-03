# Third-party license inventory

| Material | Source and terms |
| --- | --- |
| Supabase Docker stack definitions and initialization files | [Pinned upstream manifest](apps/provisioner/upstream/manifest.json), [Apache-2.0 license](apps/provisioner/upstream/LICENSE) |
| jose browser dependencies | [Pinned vendored manifest](apps/provisioner/dependencies/manifest.json), [MIT license](apps/provisioner/dependencies/jose/LICENSE.md) |
| Dashboard icons | [Lucide and Feather notices](apps/api/web/icons/LICENSE) |
| Go and npm dependencies | 24 Go modules in the dependency graph contain upstream license files with Apache-2.0, BSD, MIT and ISC terms. The npm lockfiles cover 12 packages with MIT, 0BSD or Apache-2.0 metadata. The compiled artifact and package notice review remains pending. |
| Container images and OS packages | References in Dockerfiles, Compose files and the Supabase manifest; per-image and transitive package review pending |

The [Apache-2.0 license](LICENSE) covers original nBase material. Upstream terms continue to apply to imported files. The license of the Supabase repository alone does not establish the redistribution terms for every image, bundled package or extension.

## Upstream container components

These are the source project licenses for the primary components referenced by the Dockerfiles, Compose files and pinned Supabase bundle.

| Components | Source license |
| --- | --- |
| Supabase Studio and Docker definitions | Apache-2.0 ([Supabase](apps/provisioner/upstream/LICENSE)) |
| Supabase Auth and Edge Runtime | MIT ([Auth](https://github.com/supabase/auth), [Edge Runtime](https://github.com/supabase/edge-runtime)) |
| Supabase Realtime, Storage API, Postgres Meta and Supavisor | Apache-2.0 ([Realtime](https://github.com/supabase/realtime), [Storage](https://github.com/supabase/storage), [Postgres Meta](https://github.com/supabase/postgres-meta), [Supavisor](https://github.com/supabase/supavisor)) |
| PostgreSQL and Supabase Postgres | PostgreSQL License ([PostgreSQL](https://www.postgresql.org/about/licence/), [Supabase Postgres](https://github.com/supabase/postgres)) |
| PostgREST | MIT ([PostgREST](https://github.com/PostgREST/postgrest)) |
| Envoy, imgproxy, Caddy, cloudflared and Docker CLI | Apache-2.0 ([Envoy](https://github.com/envoyproxy/envoy), [imgproxy](https://github.com/imgproxy/imgproxy), [Caddy](https://github.com/caddyserver/caddy), [cloudflared](https://github.com/cloudflare/cloudflared), [Docker CLI](https://github.com/docker/cli)) |
| BusyBox | GPL version 2 ([BusyBox licensing](https://busybox.net/license.html)) |
| Go runtime and standard library | BSD-3-Clause ([Go license](https://go.dev/LICENSE)) |

Alpine and the upstream service images contain packages with their own licenses. Before distributing prebuilt images, inventory the exact image digests and their packages and extensions. Include the required attribution and corresponding-source materials for packages such as BusyBox.
