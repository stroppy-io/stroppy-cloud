-- sqld:up
CREATE TABLE presets (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL,
    description text NOT NULL,
    definition jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);
CREATE INDEX presets_page_idx ON presets (tenant_id, created_at DESC, id DESC);

CREATE TABLE matrices (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL,
    description text NOT NULL,
    definition jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);
CREATE INDEX matrices_page_idx ON matrices (tenant_id, created_at DESC, id DESC);

CREATE TABLE matrix_runs (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    matrix_id uuid NOT NULL,
    name text NOT NULL,
    idempotency_key text NOT NULL,
    snapshot jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, matrix_id, idempotency_key)
);
CREATE INDEX matrix_runs_page_idx ON matrix_runs (tenant_id, created_at DESC, id DESC);

CREATE TABLE matrix_run_cells (
    matrix_run_id uuid NOT NULL REFERENCES matrix_runs (id) ON DELETE CASCADE,
    cell_index integer NOT NULL,
    run_id uuid REFERENCES runs (id) ON DELETE SET NULL,
    refusal text NOT NULL DEFAULT '',
    PRIMARY KEY (matrix_run_id, cell_index)
);
CREATE INDEX matrix_run_cells_run_idx ON matrix_run_cells (run_id) WHERE run_id IS NOT NULL;

-- sqld:down
DROP TABLE matrix_run_cells;
DROP TABLE matrix_runs;
DROP TABLE matrices;
DROP TABLE presets;
