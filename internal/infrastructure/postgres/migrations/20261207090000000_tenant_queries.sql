-- sqld:up
CREATE TABLE tenant_queries (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    spec jsonb NOT NULL,
    created_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);
CREATE INDEX tenant_queries_page_idx ON tenant_queries (tenant_id, created_at DESC, id DESC);

-- sqld:down
DROP TABLE tenant_queries;
