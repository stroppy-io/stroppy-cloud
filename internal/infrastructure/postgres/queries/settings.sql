-- name: EnsureSettings :one
INSERT INTO tenant_settings (tenant_id) VALUES (@tenant_id)
ON CONFLICT (tenant_id) DO UPDATE SET tenant_id = EXCLUDED.tenant_id
RETURNING tenant_id, run_retention_days, rating_tenant, rating_global, default_keep, notification_emails, updated_at,
    queue_pause, queue_spare_machines, queue_creating_at_once, queue_stop_after_failures, queue_at_once, queue_counts_from;

-- name: UpdateSettings :one
UPDATE tenant_settings
SET run_retention_days  = COALESCE(@run_retention_days::bigint, run_retention_days),
    rating_tenant       = COALESCE(@rating_tenant::boolean, rating_tenant),
    rating_global       = COALESCE(@rating_global::boolean, rating_global),
    default_keep        = COALESCE(@default_keep::text, default_keep),
    notification_emails = COALESCE(@notification_emails::jsonb, notification_emails),
    queue_pause         = COALESCE(@queue_pause::text, queue_pause),
    queue_spare_machines = COALESCE(@queue_spare_machines::bigint, queue_spare_machines),
    queue_creating_at_once = COALESCE(@queue_creating_at_once::bigint, queue_creating_at_once),
    queue_stop_after_failures = COALESCE(@queue_stop_after_failures::bigint, queue_stop_after_failures),
    queue_at_once       = COALESCE(@queue_at_once::jsonb, queue_at_once),
    queue_counts_from   = CASE
        WHEN COALESCE(@queue_pause::text, queue_pause) <> queue_pause
          OR COALESCE(@queue_stop_after_failures::bigint, queue_stop_after_failures) <> queue_stop_after_failures
        THEN now() ELSE queue_counts_from END,
    updated_at          = now()
WHERE tenant_id = @tenant_id
RETURNING tenant_id, run_retention_days, rating_tenant, rating_global, default_keep, notification_emails, updated_at,
    queue_pause, queue_spare_machines, queue_creating_at_once, queue_stop_after_failures, queue_at_once, queue_counts_from;
