-- sqld:up
ALTER TABLE "public"."tenant_settings" ADD COLUMN "queue_at_once" jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE "public"."tenant_settings" ADD COLUMN "queue_counts_from" timestamptz NOT NULL DEFAULT now();
ALTER TABLE "public"."tenant_settings" ADD COLUMN "queue_pause" text NOT NULL DEFAULT ''::text;
ALTER TABLE "public"."tenant_settings" ADD COLUMN "queue_spare_machines" int4 NOT NULL DEFAULT 0;
ALTER TABLE "public"."tenant_settings" ADD COLUMN "queue_stop_after_failures" int4 NOT NULL DEFAULT 0;
ALTER TABLE "public"."tenant_settings" ADD CONSTRAINT "tenant_settings_queue_pause_check" CHECK (queue_pause = ANY (ARRAY[''::text, 'user'::text, 'failures'::text]));

-- sqld:down
ALTER TABLE "public"."tenant_settings" DROP CONSTRAINT "tenant_settings_queue_pause_check";
ALTER TABLE "public"."tenant_settings" DROP COLUMN "queue_stop_after_failures";
ALTER TABLE "public"."tenant_settings" DROP COLUMN "queue_spare_machines";
ALTER TABLE "public"."tenant_settings" DROP COLUMN "queue_pause";
ALTER TABLE "public"."tenant_settings" DROP COLUMN "queue_counts_from";
ALTER TABLE "public"."tenant_settings" DROP COLUMN "queue_at_once";
