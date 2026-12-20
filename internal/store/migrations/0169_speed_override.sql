-- Preserve manual caps, including the cap hidden by a temporary throttle.
-- A tariff's own value is inherited unless the saved cap differs.
ALTER TABLE users ADD COLUMN speed_override INTEGER NOT NULL DEFAULT 0;
UPDATE users SET speed_override = CASE WHEN abuse_action = 'throttle' THEN abuse_prev_speed ELSE speed_limit END
WHERE speed_override = 0
  AND NOT EXISTS (SELECT 1 FROM schema_migrations WHERE version = '0154_speed_override.sql')
  AND (CASE WHEN abuse_action = 'throttle' THEN abuse_prev_speed ELSE speed_limit END) > 0
  AND (plan_id = 0 OR (CASE WHEN abuse_action = 'throttle' THEN abuse_prev_speed ELSE speed_limit END)
      <> COALESCE((SELECT speed_limit FROM tariff_plans WHERE id = users.plan_id), 0));
