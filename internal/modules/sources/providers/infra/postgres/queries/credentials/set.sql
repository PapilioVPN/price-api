UPDATE providers
SET credentials = $2, updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, credentials;
