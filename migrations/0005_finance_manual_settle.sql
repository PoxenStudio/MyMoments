ALTER TABLE finance_exchange_links DROP COLUMN is_manual;

ALTER TABLE idempotency_keys ADD COLUMN request_hash TEXT NOT NULL DEFAULT '';
