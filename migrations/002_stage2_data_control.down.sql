DROP TRIGGER IF EXISTS device_reported_states_immutable ON device_reported_states;
DROP TRIGGER IF EXISTS device_desired_states_immutable ON device_desired_states;
DROP TRIGGER IF EXISTS configuration_versions_immutable ON configuration_versions;
DROP TRIGGER IF EXISTS policy_versions_immutable ON policy_versions;

DROP INDEX IF EXISTS device_reported_states_revision_idx;
DROP INDEX IF EXISTS ingested_messages_identity_hash_idx;
ALTER TABLE ingested_messages
    DROP CONSTRAINT IF EXISTS ingested_messages_sequence_positive,
    DROP CONSTRAINT IF EXISTS ingested_messages_payload_hash_length;
ALTER TABLE configuration_versions ALTER COLUMN version DROP DEFAULT;
ALTER TABLE policy_versions ALTER COLUMN version DROP DEFAULT;
DROP SEQUENCE IF EXISTS configuration_versions_version_seq;
DROP SEQUENCE IF EXISTS policy_versions_version_seq;
