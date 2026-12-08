-- A long-running operation (AIP-151) may carry the input it was started with,
-- for example the settlement CSV of a reconciliation. Storing it lets the
-- worker run the operation later without the client holding a request open.
BEGIN;

ALTER TABLE operations ADD COLUMN input jsonb;

COMMIT;
