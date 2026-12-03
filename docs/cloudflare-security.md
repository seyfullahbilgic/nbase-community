# Cloudflare security controls for nBase

> Experimental Supabase path. Full upstream runtime acceptance is pending. Use an isolated evaluation host.


## Console and Studio access

Require an explicit administrator allowlist for the Console and Studio in Cloudflare Access. Keep both origins in the same Access application if the Studio iframe needs a shared authentication flow. nBase continues to enforce platform authentication, MFA and project roles. Use the Data API's project credentials and PostgreSQL RLS for SDK requests.

Restrict edge ingress to HTTPS, rate-limit abuse-sensitive authentication routes and keep operator API-key access on a private route. Exclude authentication, private Storage and user-specific responses from shared caching. Preserve Studio's frame and content-security policies for authorized embeds.

## Operator SSH

Where SSH over Tunnel is enabled, scope the Access policy to operators and keep SSH key authentication enabled at the origin.

```sh
ssh -o ProxyCommand='cloudflared access ssh --hostname ssh.example.com' \
  operator@ssh.example.com
```

Keep a tested recovery route before changing direct SSH access.

## Encrypted backups

Use a private R2 bucket and a credential scoped to that bucket. Supply `NBASE_BACKUP_S3_ENDPOINT`, `NBASE_BACKUP_S3_BUCKET`, `NBASE_BACKUP_S3_ACCESS_KEY` and `NBASE_BACKUP_S3_SECRET_KEY` in the backup settings or private credential file. Set restrictive permissions on that file.

The nightly backup script defaults to the checkout at `/opt/nbase` and a credential file at `/etc/nbase/r2-backup.env`. For existing installations or custom paths, set `NBASE_BACKUP_REPO` and `NBASE_BACKUP_CREDENTIALS_FILE` in a systemd service override. Keep credentials in the protected file referenced by the service. Verify the repository path and the target bucket with `nightly-backup.py --check` before enabling the timer.

The supplied timer uses the 03:00–03:59 Europe/Istanbul maintenance window. The runner defers when a project operation is active, checks storage capacity and verifies a remote replication receipt after each project backup. Keep the encryption key separately and verify restoration on an isolated host.
