-- +goose Up
ALTER TABLE asset_pricing_settings
    ADD COLUMN group_priorities JSONB NOT NULL DEFAULT '[]'::jsonb;

-- +goose Down
ALTER TABLE asset_pricing_settings DROP COLUMN group_priorities;
