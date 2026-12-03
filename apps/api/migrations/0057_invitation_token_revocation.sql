-- Old invitation tokens were returned to their issuer. Their authentication
-- context (including organization-scoped PATs) was not recorded, so all pending
-- invitations must be reissued. Existing users and memberships are unchanged.
DELETE FROM organization_invitations;
