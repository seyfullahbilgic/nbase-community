# Supabase upstream and nBase overlay

Upstream: https://github.com/supabase/supabase/tree/0bd4b8db484b1dc0b76428e569fe4ccd1f10ef15/docker

`upstream/` contains pristine Compose and selected runtime assets, Apache-2.0 license, and SHA256 manifest. `compose.json` is the JSON conversion of that exact YAML. nBase overlays resource names, labels, networks, persistence and security defaults in Go; it does not rewrite upstream services.

Offline Edge Runtime bootstrap: the extracted `functions/main/index.ts` import `jsr:@panva/jose@6` is mapped to the same maintainer's vendored `jose` npm package 6.1.3. Its archive SHA512 was verified against official npm registry metadata; its MIT license is included. No TLS or JWT verification is disabled. A dependency-free `nbase-health` function is added. Original upstream source and manifest remain unchanged. User functions with external imports require a separately reviewed dependency-bundling/egress workflow; tenant networks have no general Internet egress.
