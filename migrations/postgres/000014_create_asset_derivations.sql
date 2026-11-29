-- +goose Up
CREATE TABLE asset_derivations (
    asset_code VARCHAR(55) PRIMARY KEY,
    source_asset_code VARCHAR(55) NOT NULL,
    multiplier TEXT NOT NULL,
    divisor TEXT NOT NULL,
    rounding_increment BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX asset_derivations_source_asset_code_idx ON asset_derivations (source_asset_code);

-- +goose Down
DROP TABLE asset_derivations;
