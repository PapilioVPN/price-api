-- +goose Up
CREATE TABLE logins (
    provider_id BIGINT PRIMARY KEY REFERENCES providers (id) ON DELETE CASCADE,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    inputs JSONB NOT NULL DEFAULT '{}',
    steps JSONB NOT NULL DEFAULT '[]',
    outputs JSONB NOT NULL DEFAULT '{}',
    auto_login JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

ALTER TABLE providers ADD COLUMN credentials JSONB;

-- +goose Down
ALTER TABLE providers DROP COLUMN credentials;
DROP TABLE logins;
