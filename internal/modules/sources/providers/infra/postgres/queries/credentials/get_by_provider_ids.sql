SELECT id, credentials FROM providers WHERE id = ANY($1::bigint[]);
