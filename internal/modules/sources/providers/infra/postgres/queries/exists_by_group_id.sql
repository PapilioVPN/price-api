SELECT EXISTS (SELECT 1 FROM providers WHERE group_id = $1);
