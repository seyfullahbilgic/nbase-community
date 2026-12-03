package main

const schema = `
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE TABLE IF NOT EXISTS organizations (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 name varchar(100) NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS projects (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
 name varchar(100) NOT NULL,
 runtime varchar(20) NOT NULL CHECK(runtime IN ('docker','kubernetes')),
 status varchar(20) NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','provisioning','ready','failed')),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,name)
);
`
