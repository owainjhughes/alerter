UPDATE monitors
SET interval_seconds = CEIL(interval_seconds / 60.0)::integer * 60
WHERE interval_seconds % 60 <> 0;
