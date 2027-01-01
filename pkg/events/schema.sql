-- Copy this into the service's first migration.
-- These two tables have no row-level security: the relay works across orgs.
-- Payloads hold IDs, dates and amounts only, never personal data.

CREATE TABLE event_outbox (
    id              uuid PRIMARY KEY,
    event_type      text        NOT NULL,
    org_id          uuid        NOT NULL,
    body            jsonb       NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    attempts        int         NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    published_at    timestamptz
);

CREATE INDEX event_outbox_pending ON event_outbox (next_attempt_at) WHERE published_at IS NULL;

CREATE TABLE event_inbox (
    event_id     uuid PRIMARY KEY,
    processed_at timestamptz NOT NULL DEFAULT now()
);
