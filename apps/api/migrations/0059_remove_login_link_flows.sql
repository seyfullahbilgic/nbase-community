-- Retire pending links after removal of password reset and invitation acceptance.
-- Existing accounts, sessions, passwords, verification emails and MFA stay intact.
DELETE FROM organization_invitations;
DELETE FROM platform_email_tokens WHERE kind = 'reset';
