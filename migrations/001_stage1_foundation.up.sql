CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE devices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'disabled')),
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (name)
);

CREATE TABLE device_credentials (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    token_hash BYTEA NOT NULL CHECK (octet_length(token_hash) = 32),
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'revoked')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMPTZ,
    UNIQUE (device_id),
    UNIQUE (token_hash)
);
CREATE INDEX device_credentials_active_lookup_idx
    ON device_credentials (token_hash) WHERE status = 'active' AND revoked_at IS NULL;

CREATE TABLE ingested_messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE RESTRICT,
    message_id UUID NOT NULL,
    message_type TEXT NOT NULL,
    canonical_payload_hash BYTEA NOT NULL,
    device_sequence BIGINT,
    sent_at TIMESTAMPTZ,
    ingested_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL DEFAULT 'accepted'
        CHECK (status IN ('accepted', 'duplicate', 'rejected', 'conflict')),
    UNIQUE (device_id, message_id)
);
CREATE INDEX ingested_messages_device_ingested_idx
    ON ingested_messages (device_id, ingested_at DESC);

CREATE TABLE observations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE RESTRICT,
    ingested_message_id UUID REFERENCES ingested_messages(id) ON DELETE RESTRICT,
    sensor_source_id TEXT NOT NULL,
    metric TEXT NOT NULL,
    value DOUBLE PRECISION,
    unit TEXT NOT NULL,
    observed_at TIMESTAMPTZ NOT NULL,
    ingested_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    quality_status TEXT NOT NULL
        CHECK (quality_status IN ('valid', 'missing', 'invalid', 'unsupported')),
    provenance JSONB NOT NULL DEFAULT '{}'::jsonb,
    spatial_context JSONB NOT NULL DEFAULT '{}'::jsonb,
    temporal_resolution TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX observations_latest_lookup_idx
    ON observations (device_id, observed_at DESC, ingested_at DESC, id DESC);
CREATE INDEX observations_sensor_metric_idx
    ON observations (device_id, sensor_source_id, metric, observed_at DESC);

CREATE TABLE device_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE RESTRICT,
    ingested_message_id UUID REFERENCES ingested_messages(id) ON DELETE RESTRICT,
    event_type TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    ingested_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX device_events_device_time_idx
    ON device_events (device_id, occurred_at DESC, ingested_at DESC, id DESC);

CREATE TABLE policy_versions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    version BIGINT NOT NULL UNIQUE,
    policy JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE configuration_versions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    version BIGINT NOT NULL UNIQUE,
    configuration JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE device_desired_states (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE RESTRICT,
    revision BIGINT NOT NULL,
    policy_version_id UUID REFERENCES policy_versions(id),
    configuration_version_id UUID REFERENCES configuration_versions(id),
    desired JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (device_id, revision)
);
CREATE INDEX device_desired_states_latest_idx
    ON device_desired_states (device_id, revision DESC);

CREATE TABLE device_reported_states (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE RESTRICT,
    desired_revision BIGINT NOT NULL,
    observed_report_revision BIGINT,
    reported JSONB NOT NULL,
    reported_at TIMESTAMPTZ NOT NULL,
    ingested_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX device_reported_states_latest_idx
    ON device_reported_states (device_id, reported_at DESC, ingested_at DESC, id DESC);

CREATE OR REPLACE FUNCTION reject_history_mutation()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'append-only history table does not permit update or delete';
END;
$$;

CREATE TRIGGER observations_append_only
BEFORE UPDATE OR DELETE ON observations
FOR EACH ROW EXECUTE FUNCTION reject_history_mutation();

CREATE TRIGGER device_events_append_only
BEFORE UPDATE OR DELETE ON device_events
FOR EACH ROW EXECUTE FUNCTION reject_history_mutation();
