-- Copy this into a migration of every service that keeps an owner's data.
-- No row means the org was never suspended.

CREATE TABLE org_status (
    org_id     uuid PRIMARY KEY,
    suspended  boolean     NOT NULL,
    changed_at timestamptz NOT NULL
);
ALTER TABLE org_status ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_status FORCE ROW LEVEL SECURITY;
CREATE POLICY own_org ON org_status
    USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
