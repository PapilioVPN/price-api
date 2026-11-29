-- +goose Up
ALTER TABLE assets ADD COLUMN is_hidden BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE assets DROP COLUMN is_hidden;
