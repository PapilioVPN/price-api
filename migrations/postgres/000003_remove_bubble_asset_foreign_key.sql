-- +goose Up
ALTER TABLE bubbles DROP CONSTRAINT bubbles_asset_code_fkey;

-- +goose Down
ALTER TABLE bubbles ADD CONSTRAINT bubbles_asset_code_fkey
    FOREIGN KEY (code) REFERENCES assets (code) ON DELETE CASCADE;
