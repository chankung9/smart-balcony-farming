CREATE SEQUENCE policy_versions_version_seq START WITH 1;
CREATE SEQUENCE configuration_versions_version_seq START WITH 1;

ALTER TABLE policy_versions
    ALTER COLUMN version SET DEFAULT nextval('policy_versions_version_seq');
ALTER TABLE configuration_versions
    ALTER COLUMN version SET DEFAULT nextval('configuration_versions_version_seq');

SELECT setval(
    'policy_versions_version_seq',
    COALESCE((SELECT MAX(version) FROM policy_versions), 0) + 1,
    false
);
SELECT setval(
    'configuration_versions_version_seq',
    COALESCE((SELECT MAX(version) FROM configuration_versions), 0) + 1,
    false
);

ALTER TABLE ingested_messages
    ADD CONSTRAINT ingested_messages_payload_hash_length
    CHECK (octet_length(canonical_payload_hash) = 32),
    ADD CONSTRAINT ingested_messages_sequence_positive
    CHECK (device_sequence IS NULL OR device_sequence > 0);

CREATE INDEX ingested_messages_identity_hash_idx
    ON ingested_messages (device_id, message_id, canonical_payload_hash);

CREATE INDEX device_reported_states_revision_idx
    ON device_reported_states (device_id, desired_revision DESC, ingested_at DESC, id DESC);

CREATE TRIGGER policy_versions_immutable
BEFORE UPDATE OR DELETE ON policy_versions
FOR EACH ROW EXECUTE FUNCTION reject_history_mutation();

CREATE TRIGGER configuration_versions_immutable
BEFORE UPDATE OR DELETE ON configuration_versions
FOR EACH ROW EXECUTE FUNCTION reject_history_mutation();

CREATE TRIGGER device_desired_states_immutable
BEFORE UPDATE OR DELETE ON device_desired_states
FOR EACH ROW EXECUTE FUNCTION reject_history_mutation();

CREATE TRIGGER device_reported_states_immutable
BEFORE UPDATE OR DELETE ON device_reported_states
FOR EACH ROW EXECUTE FUNCTION reject_history_mutation();
