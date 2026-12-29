-- Async mutations now accept tenant sessions as well as API keys. key_id is
-- the authenticated actor ID (also used for the advisory lock and audit), not
-- necessarily an api_keys row. Keep the actor/request uniqueness and job FK;
-- retain ledger entries after session expiry/revocation without minting keys.
ALTER TABLE idempotency DROP CONSTRAINT IF EXISTS idempotency_key_id_fkey;
