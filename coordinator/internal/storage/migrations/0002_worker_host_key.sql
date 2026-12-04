-- Separate the SSH host key from the HTTP signature key.
-- public_key verifies agent request signatures, host_key pins the worker's SSH server.

ALTER TABLE workers
    ADD COLUMN host_key bytea NOT NULL DEFAULT '';
