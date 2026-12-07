package compile_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/dbkind"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/schemas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The old catalog is the oracle of what 0.7 could launch: every kind,
// version and topology it lists, with every script it lets run there. 0.8
// carries each of those tests as a package test, and a package test that
// runs a catalog script is one of them.

// workload is one cell of the catalog's matrix: the script stroppy runs,
// the kind it runs against and the protocol it speaks.
type workload struct {
	kind     catalog.DatabaseKind
	protocol catalog.Protocol
	script   string
}

func (w workload) String() string {
	return fmt.Sprintf("%s/%s/%s", w.kind, w.protocol, w.script)
}

// workloadTests are the package tests of every cell of the matrix; a cell
// with several tests carries the modes of its script.
var workloadTests = map[workload][]string{
	{catalog.MariaDB, catalog.ProtoMySQL, "banking"}:           {"stroppy/banking@v0/banking_mariadb"},
	{catalog.MySQL, catalog.ProtoMySQL, "banking"}:             {"stroppy/banking@v0/banking_mysql"},
	{catalog.OrioleDB, catalog.ProtoPg, "banking"}:             {"stroppy/banking@v0/banking_orioledb"},
	{catalog.Picodata, catalog.ProtoPicodata, "banking"}:       {"stroppy/banking@v0/banking_picodata"},
	{catalog.Postgres, catalog.ProtoPg, "banking"}:             {"stroppy/banking@v0/banking_postgres"},
	{catalog.YDB, catalog.ProtoYDBGrpc, "banking"}:             {"stroppy/banking@v0/banking_ydb"},
	{catalog.Cockroach, catalog.ProtoCockroach, "baseline"}:    {"stroppy/baseline@v0/baseline_cockroach"},
	{catalog.MariaDB, catalog.ProtoMySQL, "baseline"}:          {"stroppy/baseline@v0/baseline_mariadb"},
	{catalog.MySQL, catalog.ProtoMySQL, "baseline"}:            {"stroppy/baseline@v0/baseline_mysql"},
	{catalog.OrioleDB, catalog.ProtoPg, "baseline"}:            {"stroppy/baseline@v0/baseline_orioledb"},
	{catalog.Picodata, catalog.ProtoPicodata, "baseline"}:      {"stroppy/baseline@v0/baseline_picodata"},
	{catalog.Postgres, catalog.ProtoPg, "baseline"}:            {"stroppy/baseline@v0/baseline_postgres"},
	{catalog.YDB, catalog.ProtoYDBGrpc, "baseline"}:            {"stroppy/baseline@v0/baseline_ydb"},
	{catalog.Custom, catalog.ProtoPg, "banking/inject"}:        {"stroppy/custom@v0/banking_inject_pg"},
	{catalog.Custom, catalog.ProtoMySQL, "banking"}:            {"stroppy/custom@v0/banking_mysql"},
	{catalog.Custom, catalog.ProtoPg, "banking"}:               {"stroppy/custom@v0/banking_pg"},
	{catalog.Custom, catalog.ProtoPicodata, "banking"}:         {"stroppy/custom@v0/banking_picodata"},
	{catalog.Custom, catalog.ProtoYDBGrpc, "banking"}:          {"stroppy/custom@v0/banking_ydb_grpc"},
	{catalog.Custom, catalog.ProtoYDBGrpcs, "banking"}:         {"stroppy/custom@v0/banking_ydb_grpcs"},
	{catalog.Custom, catalog.ProtoCockroach, "baseline"}:       {"stroppy/custom@v0/baseline_cockroach"},
	{catalog.Custom, catalog.ProtoMySQL, "baseline"}:           {"stroppy/custom@v0/baseline_mysql"},
	{catalog.Custom, catalog.ProtoPg, "baseline"}:              {"stroppy/custom@v0/baseline_pg"},
	{catalog.Custom, catalog.ProtoPicodata, "baseline"}:        {"stroppy/custom@v0/baseline_picodata"},
	{catalog.Custom, catalog.ProtoYDBGrpc, "baseline"}:         {"stroppy/custom@v0/baseline_ydb_grpc"},
	{catalog.Custom, catalog.ProtoYDBGrpcs, "baseline"}:        {"stroppy/custom@v0/baseline_ydb_grpcs"},
	{catalog.Custom, catalog.ProtoCockroach, "execute_sql"}:    {"stroppy/custom@v0/execute_sql_cockroach"},
	{catalog.Custom, catalog.ProtoMySQL, "execute_sql"}:        {"stroppy/custom@v0/execute_sql_mysql"},
	{catalog.Custom, catalog.ProtoPg, "execute_sql"}:           {"stroppy/custom@v0/execute_sql_pg"},
	{catalog.Custom, catalog.ProtoPicodata, "execute_sql"}:     {"stroppy/custom@v0/execute_sql_picodata"},
	{catalog.Custom, catalog.ProtoYDBGrpc, "execute_sql"}:      {"stroppy/custom@v0/execute_sql_ydb_grpc"},
	{catalog.Custom, catalog.ProtoYDBGrpcs, "execute_sql"}:     {"stroppy/custom@v0/execute_sql_ydb_grpcs"},
	{catalog.Custom, catalog.ProtoCockroach, "simple"}:         {"stroppy/custom@v0/simple_cockroach"},
	{catalog.Custom, catalog.ProtoMySQL, "simple"}:             {"stroppy/custom@v0/simple_mysql"},
	{catalog.Custom, catalog.ProtoPg, "simple"}:                {"stroppy/custom@v0/simple_pg"},
	{catalog.Custom, catalog.ProtoPicodata, "simple"}:          {"stroppy/custom@v0/simple_picodata"},
	{catalog.Custom, catalog.ProtoYDBGrpc, "simple"}:           {"stroppy/custom@v0/simple_ydb_grpc"},
	{catalog.Custom, catalog.ProtoYDBGrpcs, "simple"}:          {"stroppy/custom@v0/simple_ydb_grpcs"},
	{catalog.Custom, catalog.ProtoCockroach, "tpcb/tx"}:        {"stroppy/custom@v0/tpcb_cockroach"},
	{catalog.Custom, catalog.ProtoMySQL, "tpcb/tx"}:            {"stroppy/custom@v0/tpcb_mysql"},
	{catalog.Custom, catalog.ProtoPg, "tpcb/tx"}:               {"stroppy/custom@v0/tpcb_pg"},
	{catalog.Custom, catalog.ProtoPicodata, "tpcb/tx"}:         {"stroppy/custom@v0/tpcb_picodata"},
	{catalog.Custom, catalog.ProtoCockroach, "tpcb/procs"}:     {"stroppy/custom@v0/tpcb_procs_cockroach"},
	{catalog.Custom, catalog.ProtoMySQL, "tpcb/procs"}:         {"stroppy/custom@v0/tpcb_procs_mysql"},
	{catalog.Custom, catalog.ProtoPg, "tpcb/procs"}:            {"stroppy/custom@v0/tpcb_procs_pg"},
	{catalog.Custom, catalog.ProtoYDBGrpc, "tpcb/tx"}:          {"stroppy/custom@v0/tpcb_ydb_grpc"},
	{catalog.Custom, catalog.ProtoYDBGrpcs, "tpcb/tx"}:         {"stroppy/custom@v0/tpcb_ydb_grpcs"},
	{catalog.Custom, catalog.ProtoCockroach, "tpcc/tx"}:        {"stroppy/custom@v0/tpcc_cockroach"},
	{catalog.Custom, catalog.ProtoMySQL, "tpcc/tx"}:            {"stroppy/custom@v0/tpcc_mysql"},
	{catalog.Custom, catalog.ProtoPg, "tpcc/tx"}:               {"stroppy/custom@v0/tpcc_pg"},
	{catalog.Custom, catalog.ProtoPicodata, "tpcc/tx"}:         {"stroppy/custom@v0/tpcc_picodata"},
	{catalog.Custom, catalog.ProtoCockroach, "tpcc/procs"}:     {"stroppy/custom@v0/tpcc_procs_cockroach"},
	{catalog.Custom, catalog.ProtoMySQL, "tpcc/procs"}:         {"stroppy/custom@v0/tpcc_procs_mysql"},
	{catalog.Custom, catalog.ProtoPg, "tpcc/procs"}:            {"stroppy/custom@v0/tpcc_procs_pg"},
	{catalog.Custom, catalog.ProtoYDBGrpc, "tpcc/tx"}:          {"stroppy/custom@v0/tpcc_ydb_grpc"},
	{catalog.Custom, catalog.ProtoYDBGrpcs, "tpcc/tx"}:         {"stroppy/custom@v0/tpcc_ydb_grpcs"},
	{catalog.Custom, catalog.ProtoMySQL, "tpcds"}:              {"stroppy/custom@v0/tpcds_mysql"},
	{catalog.Custom, catalog.ProtoPg, "tpcds"}:                 {"stroppy/custom@v0/tpcds_pg"},
	{catalog.Custom, catalog.ProtoPicodata, "tpcds"}:           {"stroppy/custom@v0/tpcds_picodata"},
	{catalog.Custom, catalog.ProtoYDBGrpc, "tpcds"}:            {"stroppy/custom@v0/tpcds_ydb_grpc"},
	{catalog.Custom, catalog.ProtoYDBGrpcs, "tpcds"}:           {"stroppy/custom@v0/tpcds_ydb_grpcs"},
	{catalog.Custom, catalog.ProtoCockroach, "tpch/tx"}:        {"stroppy/custom@v0/tpch_cockroach"},
	{catalog.Custom, catalog.ProtoMySQL, "tpch/tx"}:            {"stroppy/custom@v0/tpch_mysql"},
	{catalog.Custom, catalog.ProtoPg, "tpch/tx"}:               {"stroppy/custom@v0/tpch_pg"},
	{catalog.Custom, catalog.ProtoPicodata, "tpch/tx"}:         {"stroppy/custom@v0/tpch_picodata"},
	{catalog.Custom, catalog.ProtoYDBGrpc, "tpch/tx"}:          {"stroppy/custom@v0/tpch_ydb_grpc"},
	{catalog.Custom, catalog.ProtoYDBGrpcs, "tpch/tx"}:         {"stroppy/custom@v0/tpch_ydb_grpcs"},
	{catalog.Cloudberry, catalog.ProtoPg, "execute_sql"}:       {"stroppy/execute-sql@v0/execute_sql_cloudberry"},
	{catalog.Cockroach, catalog.ProtoCockroach, "execute_sql"}: {"stroppy/execute-sql@v0/execute_sql_cockroach"},
	{catalog.Greengage, catalog.ProtoPg, "execute_sql"}:        {"stroppy/execute-sql@v0/execute_sql_greengage"},
	{catalog.Greenplum, catalog.ProtoPg, "execute_sql"}:        {"stroppy/execute-sql@v0/execute_sql_greenplum"},
	{catalog.MariaDB, catalog.ProtoMySQL, "execute_sql"}:       {"stroppy/execute-sql@v0/execute_sql_mariadb"},
	{catalog.MySQL, catalog.ProtoMySQL, "execute_sql"}:         {"stroppy/execute-sql@v0/execute_sql_mysql"},
	{catalog.OpenGPDB, catalog.ProtoPg, "execute_sql"}:         {"stroppy/execute-sql@v0/execute_sql_opengpdb"},
	{catalog.OrioleDB, catalog.ProtoPg, "execute_sql"}:         {"stroppy/execute-sql@v0/execute_sql_orioledb"},
	{catalog.Picodata, catalog.ProtoPicodata, "execute_sql"}:   {"stroppy/execute-sql@v0/execute_sql_picodata"},
	{catalog.Postgres, catalog.ProtoPg, "execute_sql"}:         {"stroppy/execute-sql@v0/execute_sql_postgres"},
	{catalog.WarehousePG, catalog.ProtoPg, "execute_sql"}:      {"stroppy/execute-sql@v0/execute_sql_warehousepg"},
	{catalog.YDB, catalog.ProtoYDBGrpc, "execute_sql"}:         {"stroppy/execute-sql@v0/execute_sql_ydb"},
	{catalog.External, catalog.ProtoPg, "banking/inject"}:      {"stroppy/external@v0/banking_inject_pg"},
	{catalog.External, catalog.ProtoMySQL, "banking"}:          {"stroppy/external@v0/banking_mysql"},
	{catalog.External, catalog.ProtoPg, "banking"}:             {"stroppy/external@v0/banking_pg"},
	{catalog.External, catalog.ProtoPicodata, "banking"}:       {"stroppy/external@v0/banking_picodata"},
	{catalog.External, catalog.ProtoYDBGrpc, "banking"}:        {"stroppy/external@v0/banking_ydb_grpc"},
	{catalog.External, catalog.ProtoYDBGrpcs, "banking"}:       {"stroppy/external@v0/banking_ydb_grpcs"},
	{catalog.External, catalog.ProtoCockroach, "baseline"}:     {"stroppy/external@v0/baseline_cockroach"},
	{catalog.External, catalog.ProtoMySQL, "baseline"}:         {"stroppy/external@v0/baseline_mysql"},
	{catalog.External, catalog.ProtoPg, "baseline"}:            {"stroppy/external@v0/baseline_pg"},
	{catalog.External, catalog.ProtoPicodata, "baseline"}:      {"stroppy/external@v0/baseline_picodata"},
	{catalog.External, catalog.ProtoYDBGrpc, "baseline"}:       {"stroppy/external@v0/baseline_ydb_grpc"},
	{catalog.External, catalog.ProtoYDBGrpcs, "baseline"}:      {"stroppy/external@v0/baseline_ydb_grpcs"},
	{catalog.External, catalog.ProtoCockroach, "execute_sql"}:  {"stroppy/external@v0/execute_sql_cockroach"},
	{catalog.External, catalog.ProtoMySQL, "execute_sql"}:      {"stroppy/external@v0/execute_sql_mysql"},
	{catalog.External, catalog.ProtoPg, "execute_sql"}:         {"stroppy/external@v0/execute_sql_pg"},
	{catalog.External, catalog.ProtoPicodata, "execute_sql"}:   {"stroppy/external@v0/execute_sql_picodata"},
	{catalog.External, catalog.ProtoYDBGrpc, "execute_sql"}:    {"stroppy/external@v0/execute_sql_ydb_grpc"},
	{catalog.External, catalog.ProtoYDBGrpcs, "execute_sql"}:   {"stroppy/external@v0/execute_sql_ydb_grpcs"},
	{catalog.External, catalog.ProtoCockroach, "simple"}:       {"stroppy/external@v0/simple_cockroach"},
	{catalog.External, catalog.ProtoMySQL, "simple"}:           {"stroppy/external@v0/simple_mysql"},
	{catalog.External, catalog.ProtoPg, "simple"}:              {"stroppy/external@v0/simple_pg"},
	{catalog.External, catalog.ProtoPicodata, "simple"}:        {"stroppy/external@v0/simple_picodata"},
	{catalog.External, catalog.ProtoYDBGrpc, "simple"}:         {"stroppy/external@v0/simple_ydb_grpc"},
	{catalog.External, catalog.ProtoYDBGrpcs, "simple"}:        {"stroppy/external@v0/simple_ydb_grpcs"},
	{catalog.External, catalog.ProtoCockroach, "tpcb/tx"}:      {"stroppy/external@v0/tpcb_cockroach"},
	{catalog.External, catalog.ProtoMySQL, "tpcb/tx"}:          {"stroppy/external@v0/tpcb_mysql"},
	{catalog.External, catalog.ProtoPg, "tpcb/tx"}:             {"stroppy/external@v0/tpcb_pg"},
	{catalog.External, catalog.ProtoPicodata, "tpcb/tx"}:       {"stroppy/external@v0/tpcb_picodata"},
	{catalog.External, catalog.ProtoCockroach, "tpcb/procs"}:   {"stroppy/external@v0/tpcb_procs_cockroach"},
	{catalog.External, catalog.ProtoMySQL, "tpcb/procs"}:       {"stroppy/external@v0/tpcb_procs_mysql"},
	{catalog.External, catalog.ProtoPg, "tpcb/procs"}:          {"stroppy/external@v0/tpcb_procs_pg"},
	{catalog.External, catalog.ProtoYDBGrpc, "tpcb/tx"}:        {"stroppy/external@v0/tpcb_ydb_grpc"},
	{catalog.External, catalog.ProtoYDBGrpcs, "tpcb/tx"}:       {"stroppy/external@v0/tpcb_ydb_grpcs"},
	{catalog.External, catalog.ProtoCockroach, "tpcc/tx"}:      {"stroppy/external@v0/tpcc_cockroach"},
	{catalog.External, catalog.ProtoMySQL, "tpcc/tx"}:          {"stroppy/external@v0/tpcc_mysql"},
	{catalog.External, catalog.ProtoPg, "tpcc/tx"}:             {"stroppy/external@v0/tpcc_pg"},
	{catalog.External, catalog.ProtoPicodata, "tpcc/tx"}:       {"stroppy/external@v0/tpcc_picodata"},
	{catalog.External, catalog.ProtoCockroach, "tpcc/procs"}:   {"stroppy/external@v0/tpcc_procs_cockroach"},
	{catalog.External, catalog.ProtoMySQL, "tpcc/procs"}:       {"stroppy/external@v0/tpcc_procs_mysql"},
	{catalog.External, catalog.ProtoPg, "tpcc/procs"}:          {"stroppy/external@v0/tpcc_procs_pg"},
	{catalog.External, catalog.ProtoYDBGrpc, "tpcc/tx"}:        {"stroppy/external@v0/tpcc_ydb_grpc"},
	{catalog.External, catalog.ProtoYDBGrpcs, "tpcc/tx"}:       {"stroppy/external@v0/tpcc_ydb_grpcs"},
	{catalog.External, catalog.ProtoMySQL, "tpcds"}:            {"stroppy/external@v0/tpcds_mysql"},
	{catalog.External, catalog.ProtoPg, "tpcds"}:               {"stroppy/external@v0/tpcds_pg"},
	{catalog.External, catalog.ProtoPicodata, "tpcds"}:         {"stroppy/external@v0/tpcds_picodata"},
	{catalog.External, catalog.ProtoYDBGrpc, "tpcds"}:          {"stroppy/external@v0/tpcds_ydb_grpc"},
	{catalog.External, catalog.ProtoYDBGrpcs, "tpcds"}:         {"stroppy/external@v0/tpcds_ydb_grpcs"},
	{catalog.External, catalog.ProtoCockroach, "tpch/tx"}:      {"stroppy/external@v0/tpch_cockroach"},
	{catalog.External, catalog.ProtoMySQL, "tpch/tx"}:          {"stroppy/external@v0/tpch_mysql"},
	{catalog.External, catalog.ProtoPg, "tpch/tx"}:             {"stroppy/external@v0/tpch_pg"},
	{catalog.External, catalog.ProtoPicodata, "tpch/tx"}:       {"stroppy/external@v0/tpch_picodata"},
	{catalog.External, catalog.ProtoYDBGrpc, "tpch/tx"}:        {"stroppy/external@v0/tpch_ydb_grpc"},
	{catalog.External, catalog.ProtoYDBGrpcs, "tpch/tx"}:       {"stroppy/external@v0/tpch_ydb_grpcs"},
	{catalog.Noop, catalog.ProtoNoop, "banking"}:               {"stroppy/noop@v0/banking"},
	{catalog.Noop, catalog.ProtoNoop, "banking/inject"}:        {"stroppy/noop@v0/banking_inject"},
	{catalog.Noop, catalog.ProtoNoop, "baseline"}:              {"stroppy/noop@v0/baseline"},
	{catalog.Noop, catalog.ProtoNoop, "execute_sql"}:           {"stroppy/noop@v0/execute_sql"},
	{catalog.Noop, catalog.ProtoNoop, "simple"}:                {"stroppy/noop@v0/simple"},
	{catalog.Noop, catalog.ProtoNoop, "tpcb/tx"}:               {"stroppy/noop@v0/tpcb"},
	{catalog.Noop, catalog.ProtoNoop, "tpcb/procs"}:            {"stroppy/noop@v0/tpcb_procs"},
	{catalog.Noop, catalog.ProtoNoop, "tpcc/tx"}:               {"stroppy/noop@v0/tpcc"},
	{catalog.Noop, catalog.ProtoNoop, "tpcc/procs"}:            {"stroppy/noop@v0/tpcc_procs"},
	{catalog.Noop, catalog.ProtoNoop, "tpcds"}:                 {"stroppy/noop@v0/tpcds"},
	{catalog.Noop, catalog.ProtoNoop, "tpch/tx"}:               {"stroppy/noop@v0/tpch"},
	{catalog.PgNoop, catalog.ProtoPg, "banking"}:               {"stroppy/pg-noop@v0/banking"},
	{catalog.PgNoop, catalog.ProtoPg, "banking/inject"}:        {"stroppy/pg-noop@v0/banking_inject"},
	{catalog.PgNoop, catalog.ProtoPg, "baseline"}:              {"stroppy/pg-noop@v0/baseline"},
	{catalog.PgNoop, catalog.ProtoPg, "execute_sql"}:           {"stroppy/pg-noop@v0/execute_sql"},
	{catalog.PgNoop, catalog.ProtoPg, "simple"}:                {"stroppy/pg-noop@v0/simple"},
	{catalog.PgNoop, catalog.ProtoPg, "tpcb/tx"}:               {"stroppy/pg-noop@v0/tpcb"},
	{catalog.PgNoop, catalog.ProtoPg, "tpcb/procs"}:            {"stroppy/pg-noop@v0/tpcb_procs"},
	{catalog.PgNoop, catalog.ProtoPg, "tpcc/tx"}:               {"stroppy/pg-noop@v0/tpcc"},
	{catalog.PgNoop, catalog.ProtoPg, "tpcc/procs"}:            {"stroppy/pg-noop@v0/tpcc_procs"},
	{catalog.PgNoop, catalog.ProtoPg, "tpcds"}:                 {"stroppy/pg-noop@v0/tpcds"},
	{catalog.PgNoop, catalog.ProtoPg, "tpch/tx"}:               {"stroppy/pg-noop@v0/tpch"},
	{catalog.Postgres, catalog.ProtoPg, "tpcb/tx"}:             {"stroppy/postgres-tpcb@v0/tpcb"},
	{catalog.Cockroach, catalog.ProtoCockroach, "tpcb/tx"}:     {"stroppy/postgres-tpcb@v0/tpcb_cockroach"},
	{catalog.MariaDB, catalog.ProtoMySQL, "tpcb/tx"}:           {"stroppy/postgres-tpcb@v0/tpcb_mariadb"},
	{catalog.MySQL, catalog.ProtoMySQL, "tpcb/tx"}:             {"stroppy/postgres-tpcb@v0/tpcb_mysql"},
	{catalog.OrioleDB, catalog.ProtoPg, "tpcb/tx"}:             {"stroppy/postgres-tpcb@v0/tpcb_orioledb"},
	{catalog.Picodata, catalog.ProtoPicodata, "tpcb/tx"}:       {"stroppy/postgres-tpcb@v0/tpcb_picodata"},
	{catalog.Postgres, catalog.ProtoPg, "tpcb/procs"}:          {"stroppy/postgres-tpcb@v0/tpcb_procs"},
	{catalog.Cockroach, catalog.ProtoCockroach, "tpcb/procs"}:  {"stroppy/postgres-tpcb@v0/tpcb_procs_cockroach"},
	{catalog.MariaDB, catalog.ProtoMySQL, "tpcb/procs"}:        {"stroppy/postgres-tpcb@v0/tpcb_procs_mariadb"},
	{catalog.MySQL, catalog.ProtoMySQL, "tpcb/procs"}:          {"stroppy/postgres-tpcb@v0/tpcb_procs_mysql"},
	{catalog.OrioleDB, catalog.ProtoPg, "tpcb/procs"}:          {"stroppy/postgres-tpcb@v0/tpcb_procs_orioledb"},
	{catalog.YDB, catalog.ProtoYDBGrpc, "tpcb/tx"}:             {"stroppy/postgres-tpcb@v0/tpcb_ydb"},
	{catalog.Postgres, catalog.ProtoPg, "tpcc/tx"}:             {"stroppy/postgres-tpcc@v0/tpcc"},
	{catalog.Cockroach, catalog.ProtoCockroach, "tpcc/tx"}:     {"stroppy/postgres-tpcc@v0/tpcc_cockroach"},
	{catalog.MariaDB, catalog.ProtoMySQL, "tpcc/tx"}:           {"stroppy/postgres-tpcc@v0/tpcc_mariadb"},
	{catalog.MySQL, catalog.ProtoMySQL, "tpcc/tx"}:             {"stroppy/postgres-tpcc@v0/tpcc_mysql"},
	{catalog.OrioleDB, catalog.ProtoPg, "tpcc/tx"}:             {"stroppy/postgres-tpcc@v0/tpcc_orioledb"},
	{catalog.Picodata, catalog.ProtoPicodata, "tpcc/tx"}:       {"stroppy/postgres-tpcc@v0/tpcc_picodata"},
	{catalog.YDB, catalog.ProtoYDBGrpc, "tpcc/tx"}:             {"stroppy/postgres-tpcc@v0/tpcc_ydb"},
	{catalog.Postgres, catalog.ProtoPg, "tpcds"}: {
		"stroppy/postgres-tpcds@v0/tpcds",
		"stroppy/postgres-tpcds@v0/tpcds_benchmark",
		"stroppy/postgres-tpcds@v0/tpcds_queries",
	},
	{catalog.MariaDB, catalog.ProtoMySQL, "tpcds"}: {
		"stroppy/postgres-tpcds@v0/tpcds_benchmark_mariadb",
		"stroppy/postgres-tpcds@v0/tpcds_mariadb",
		"stroppy/postgres-tpcds@v0/tpcds_queries_mariadb",
	},
	{catalog.MySQL, catalog.ProtoMySQL, "tpcds"}: {
		"stroppy/postgres-tpcds@v0/tpcds_benchmark_mysql",
		"stroppy/postgres-tpcds@v0/tpcds_mysql",
		"stroppy/postgres-tpcds@v0/tpcds_queries_mysql",
	},
	{catalog.OrioleDB, catalog.ProtoPg, "tpcds"}: {
		"stroppy/postgres-tpcds@v0/tpcds_benchmark_orioledb",
		"stroppy/postgres-tpcds@v0/tpcds_orioledb",
		"stroppy/postgres-tpcds@v0/tpcds_queries_orioledb",
	},
	{catalog.Cloudberry, catalog.ProtoPg, "tpcds"}:     {"stroppy/postgres-tpcds@v0/tpcds_cloudberry"},
	{catalog.Greengage, catalog.ProtoPg, "tpcds"}:      {"stroppy/postgres-tpcds@v0/tpcds_greengage"},
	{catalog.Greenplum, catalog.ProtoPg, "tpcds"}:      {"stroppy/postgres-tpcds@v0/tpcds_greenplum"},
	{catalog.OpenGPDB, catalog.ProtoPg, "tpcds"}:       {"stroppy/postgres-tpcds@v0/tpcds_opengpdb"},
	{catalog.Picodata, catalog.ProtoPicodata, "tpcds"}: {"stroppy/postgres-tpcds@v0/tpcds_picodata"},
	{catalog.WarehousePG, catalog.ProtoPg, "tpcds"}:    {"stroppy/postgres-tpcds@v0/tpcds_warehousepg"},
	{catalog.YDB, catalog.ProtoYDBGrpc, "tpcds"}:       {"stroppy/postgres-tpcds@v0/tpcds_ydb"},
	{catalog.Postgres, catalog.ProtoPg, "tpch/tx"}: {
		"stroppy/postgres-tpch@v0/tpch",
		"stroppy/postgres-tpch@v0/tpch_full",
		"stroppy/postgres-tpch@v0/tpch_power",
		"stroppy/postgres-tpch@v0/tpch_throughput",
	},
	{catalog.Cloudberry, catalog.ProtoPg, "tpch/tx"}: {"stroppy/postgres-tpch@v0/tpch_cloudberry"},
	{catalog.Cockroach, catalog.ProtoCockroach, "tpch/tx"}: {
		"stroppy/postgres-tpch@v0/tpch_cockroach",
		"stroppy/postgres-tpch@v0/tpch_full_cockroach",
		"stroppy/postgres-tpch@v0/tpch_power_cockroach",
		"stroppy/postgres-tpch@v0/tpch_throughput_cockroach",
	},
	{catalog.MariaDB, catalog.ProtoMySQL, "tpch/tx"}: {
		"stroppy/postgres-tpch@v0/tpch_full_mariadb",
		"stroppy/postgres-tpch@v0/tpch_mariadb",
		"stroppy/postgres-tpch@v0/tpch_power_mariadb",
		"stroppy/postgres-tpch@v0/tpch_throughput_mariadb",
	},
	{catalog.MySQL, catalog.ProtoMySQL, "tpch/tx"}: {
		"stroppy/postgres-tpch@v0/tpch_full_mysql",
		"stroppy/postgres-tpch@v0/tpch_mysql",
		"stroppy/postgres-tpch@v0/tpch_power_mysql",
		"stroppy/postgres-tpch@v0/tpch_throughput_mysql",
	},
	{catalog.OrioleDB, catalog.ProtoPg, "tpch/tx"}: {
		"stroppy/postgres-tpch@v0/tpch_full_orioledb",
		"stroppy/postgres-tpch@v0/tpch_orioledb",
		"stroppy/postgres-tpch@v0/tpch_power_orioledb",
		"stroppy/postgres-tpch@v0/tpch_throughput_orioledb",
	},
	{catalog.Greengage, catalog.ProtoPg, "tpch/tx"}:           {"stroppy/postgres-tpch@v0/tpch_greengage"},
	{catalog.Greenplum, catalog.ProtoPg, "tpch/tx"}:           {"stroppy/postgres-tpch@v0/tpch_greenplum"},
	{catalog.OpenGPDB, catalog.ProtoPg, "tpch/tx"}:            {"stroppy/postgres-tpch@v0/tpch_opengpdb"},
	{catalog.Picodata, catalog.ProtoPicodata, "tpch/tx"}:      {"stroppy/postgres-tpch@v0/tpch_picodata"},
	{catalog.WarehousePG, catalog.ProtoPg, "tpch/tx"}:         {"stroppy/postgres-tpch@v0/tpch_warehousepg"},
	{catalog.YDB, catalog.ProtoYDBGrpc, "tpch/tx"}:            {"stroppy/postgres-tpch@v0/tpch_ydb"},
	{catalog.Cloudberry, catalog.ProtoPg, "simple"}:           {"stroppy/simple@v0/simple_cloudberry"},
	{catalog.Cockroach, catalog.ProtoCockroach, "simple"}:     {"stroppy/simple@v0/simple_cockroach"},
	{catalog.Greengage, catalog.ProtoPg, "simple"}:            {"stroppy/simple@v0/simple_greengage"},
	{catalog.Greenplum, catalog.ProtoPg, "simple"}:            {"stroppy/simple@v0/simple_greenplum"},
	{catalog.MariaDB, catalog.ProtoMySQL, "simple"}:           {"stroppy/simple@v0/simple_mariadb"},
	{catalog.MySQL, catalog.ProtoMySQL, "simple"}:             {"stroppy/simple@v0/simple_mysql"},
	{catalog.OpenGPDB, catalog.ProtoPg, "simple"}:             {"stroppy/simple@v0/simple_opengpdb"},
	{catalog.OrioleDB, catalog.ProtoPg, "simple"}:             {"stroppy/simple@v0/simple_orioledb"},
	{catalog.Picodata, catalog.ProtoPicodata, "simple"}:       {"stroppy/simple@v0/simple_picodata"},
	{catalog.Postgres, catalog.ProtoPg, "simple"}:             {"stroppy/simple@v0/simple_postgres"},
	{catalog.WarehousePG, catalog.ProtoPg, "simple"}:          {"stroppy/simple@v0/simple_warehousepg"},
	{catalog.YDB, catalog.ProtoYDBGrpc, "simple"}:             {"stroppy/simple@v0/simple_ydb"},
	{catalog.Cockroach, catalog.ProtoCockroach, "tpcc/procs"}: {"stroppy/tpcc-procs@v0/tpcc_procs_cockroach"},
	{catalog.MariaDB, catalog.ProtoMySQL, "tpcc/procs"}:       {"stroppy/tpcc-procs@v0/tpcc_procs_mariadb"},
	{catalog.MySQL, catalog.ProtoMySQL, "tpcc/procs"}:         {"stroppy/tpcc-procs@v0/tpcc_procs_mysql"},
	{catalog.OrioleDB, catalog.ProtoPg, "tpcc/procs"}:         {"stroppy/tpcc-procs@v0/tpcc_procs_orioledb"},
	{catalog.Postgres, catalog.ProtoPg, "tpcc/procs"}:         {"stroppy/tpcc-procs@v0/tpcc_procs_postgres"},
	{catalog.YDBManaged, catalog.ProtoYDBGrpcs, "banking"}: {
		"stroppy/ydb-managed@v0/banking_dedicated",
		"stroppy/ydb-managed@v0/banking_serverless",
	},
	{catalog.YDBManaged, catalog.ProtoYDBGrpcs, "baseline"}: {
		"stroppy/ydb-managed@v0/baseline_dedicated",
		"stroppy/ydb-managed@v0/baseline_serverless",
	},
	{catalog.YDBManaged, catalog.ProtoYDBGrpcs, "execute_sql"}: {
		"stroppy/ydb-managed@v0/execute_sql_dedicated",
		"stroppy/ydb-managed@v0/execute_sql_serverless",
	},
	{catalog.YDBManaged, catalog.ProtoYDBGrpcs, "simple"}: {"stroppy/ydb-managed@v0/simple_dedicated"},
	{catalog.YDBManaged, catalog.ProtoYDBGrpcs, "tpcb/tx"}: {
		"stroppy/ydb-managed@v0/tpcb_dedicated",
		"stroppy/ydb-managed@v0/tpcb_serverless",
	},
	{catalog.YDBManaged, catalog.ProtoYDBGrpcs, "tpcc/tx"}: {"stroppy/ydb-managed@v0/tpcc_dedicated"},
	{catalog.YDBManaged, catalog.ProtoYDBGrpcs, "tpcds"}:   {"stroppy/ydb-managed@v0/tpcds_dedicated"},
	{catalog.YDBManaged, catalog.ProtoYDBGrpcs, "tpch/tx"}: {"stroppy/ydb-managed@v0/tpch_dedicated"},
}

// catalogWorkloads are the cells the old catalog lets run: a kind runs a
// script when a version and a topology of it speak a protocol of the
// script and nothing refuses the script on that version.
func catalogWorkloads(t *testing.T) map[workload]bool {
	t.Helper()

	reg := schemas.New()
	cat, err := catalog.New(context.Background(), reg, reg, dbkind.Databases())
	require.NoError(t, err)

	bake := func(kind catalog.DatabaseKind, params map[string]any) map[string]any {
		t.Helper()

		raw, err := json.Marshal(params)
		require.NoError(t, err)
		out, err := reg.Bake(context.Background(), "db."+string(kind)+".params@1", raw)
		require.NoError(t, err, "bake %s %v", kind, params)

		var baked map[string]any
		require.NoError(t, json.Unmarshal(out, &baked))

		return baked
	}

	cells := map[workload]bool{}
	for _, db := range cat.Databases {
		for _, topo := range db.Topologies {
			for _, v := range db.Versions {
				// A kind names its version by `version` or, as OrioleDB, by `image_tag`.
				params := maps.Clone(topo.Params)
				for _, key := range []string{"version", "image_tag"} {
					if _, ok := params[key]; ok {
						params[key] = v.Version
					}
				}

				// A kind that only connects speaks the protocol the launch names.
				variants := []map[string]any{params}
				if _, named := params["protocol"]; named && len(db.Protocols) > 1 {
					variants = nil
					for _, protocol := range db.Protocols {
						variants = append(variants, maps.Clone(params))
						variants[len(variants)-1]["protocol"] = string(protocol)
					}
					if db.Kind == catalog.Custom {
						// A YDB URL carries a database path, not a name.
						for _, variant := range variants {
							protocol, _ := variant["protocol"].(string)
							if strings.HasPrefix(protocol, "ydb") {
								name, _ := variant["database"].(string)
								variant["database"] = "/" + strings.TrimPrefix(name, "/")
							}
						}
					}
				}

				for _, variant := range variants {
					baked := bake(db.Kind, variant)
					protocols := dbkind.Protocols(db.Kind, baked)
					for _, sc := range cat.Stroppy.Versions[0].Scripts {
						if dbkind.UnsupportedScript(db.Kind, v.Version, baked, sc.ID) != "" {
							continue
						}
						for _, protocol := range sc.Protocols {
							if slices.Contains(protocols, protocol) {
								cells[workload{db.Kind, protocol, sc.ID}] = true
							}
						}
					}
				}
			}
		}
	}

	return cells
}

// packRoot is packs/, where the fixture packages are read from.
const packRoot = "../../../packs"

// resolvePack reads a fixture package with its closure.
func resolvePack(t *testing.T, pkg version.Module) host.Closure {
	t.Helper()

	source := resolve.DirSource{Root: packRoot}
	files, err := resolve.ReadDir(filepath.Join(packRoot, pkg.String()))
	require.NoError(t, err)
	resolved, err := resolve.Resolve(t.Context(), source, pkg, files, nil)
	require.NoError(t, err)

	return resolved.Closure
}

func TestEveryCatalogTestHasAPackTest(t *testing.T) {
	t.Parallel()

	cells := catalogWorkloads(t)
	var missing []string
	for cell := range cells {
		if len(workloadTests[cell]) == 0 {
			missing = append(missing, cell.String())
		}
	}
	slices.Sort(missing)
	require.Empty(t, missing, "the old catalog launches tests no package carries: %v", missing)

	for cell, addresses := range workloadTests {
		require.True(t, cells[cell], "%s: a test of a cell the old catalog refused", cell)

		for _, address := range addresses {
			owner, rest, _ := strings.Cut(address, "/")
			name, key, _ := strings.Cut(rest, "/")
			parsed, err := version.ParseModule(owner + "/" + name)
			require.NoError(t, err)
			closure := resolvePack(t, parsed)

			t.Run(address, func(t *testing.T) {
				t.Parallel()

				// A Host is reset by every call: one per goroutine.
				h := host.New(provider.Builtin(), host.DefaultLimits(), nil)
				loaded, err := h.Load(t.Context(), closure, parsed, key, nil)
				require.NoError(t, err)
				t.Cleanup(loaded.Stop)
			})
		}
	}
}

// everyVersion is each topology template of a kind once per version the
// catalog lists: a package's stand is the old compiler's on every version.
func everyVersion(
	t *testing.T, ctx context.Context, kind catalog.DatabaseKind, templates []catalog.Topology,
) []catalog.Topology {
	t.Helper()

	db := catalogDatabase(t, ctx, kind)
	out := make([]catalog.Topology, 0, len(templates)*len(db.Versions))
	for _, template := range templates {
		for _, v := range db.Versions {
			topo := template
			topo.Params = maps.Clone(template.Params)
			// A kind names its version by `version` or, as OrioleDB, by `image_tag`.
			for _, key := range []string{"version", "image_tag"} {
				if _, ok := topo.Params[key]; ok {
					topo.Params[key] = v.Version
				}
			}
			topo.ID = template.ID + "@" + v.Version
			out = append(out, topo)
		}
	}

	return out
}

func catalogDatabase(t *testing.T, ctx context.Context, kind catalog.DatabaseKind) catalog.Database {
	t.Helper()

	reg := schemas.New()
	cat, err := catalog.New(ctx, reg, reg, dbkind.Databases())
	require.NoError(t, err)
	db, ok := cat.Database(kind)
	require.True(t, ok, kind)

	return db
}

// fixturePacks are the packages under packs/stroppy.
func fixturePacks(t *testing.T) []version.Module {
	t.Helper()

	matches, err := filepath.Glob(filepath.Join(packRoot, "stroppy", "*@v0"))
	require.NoError(t, err)
	require.NotEmpty(t, matches)

	out := make([]version.Module, 0, len(matches))
	for _, dir := range matches {
		pkg, err := version.ParseModule("stroppy/" + filepath.Base(dir))
		require.NoError(t, err)
		out = append(out, pkg)
	}
	slices.SortFunc(out, func(a, b version.Module) int { return strings.Compare(a.String(), b.String()) })

	return out
}

// Every fixture package evaluates with its publication checks clean, and a
// package of the matrix names no test outside it.
func TestFixturePacksEvaluateClean(t *testing.T) {
	t.Parallel()

	known := map[string]bool{}
	for _, addresses := range workloadTests {
		for _, address := range addresses {
			known[address] = true
		}
	}

	for _, pkg := range fixturePacks(t) {
		pkg := pkg
		t.Run(pkg.String(), func(t *testing.T) {
			t.Parallel()

			// A Host is reset by every call: one per goroutine.
			h := host.New(provider.Builtin(), host.DefaultLimits(), nil)
			res, err := h.Evaluate(t.Context(), resolvePack(t, pkg), pkg)
			require.NoError(t, err)

			var errors []check.Diagnostic
			for _, d := range res.Diagnostics {
				if d.Severity == check.SevError {
					errors = append(errors, d)
				}
			}
			require.Empty(t, errors, "publication checks: %+v", res.Diagnostics)

			for _, test := range res.Tests {
				address := pkg.String() + "/" + test.Key
				if !known[address] {
					// stroppy/iceberg is new in 0.8: not a test of the old catalog.
					require.Equal(t, "stroppy/iceberg@v0", pkg.String(), "%s is outside the matrix", address)
				}
			}
		})
	}
}

// The languages of a package name the same keys, and no text is empty.
func TestFixturePackLocalesMatch(t *testing.T) {
	t.Parallel()

	for _, pkg := range fixturePacks(t) {
		matches, err := filepath.Glob(filepath.Join(packRoot, pkg.String(), "locales", "*.json"))
		require.NoError(t, err)
		if len(matches) < 2 {
			continue
		}

		var first []string
		for i, path := range matches {
			raw, err := os.ReadFile(path)
			require.NoError(t, err)

			var dict map[string]string
			require.NoError(t, json.Unmarshal(raw, &dict), path)
			for key, text := range dict {
				require.NotEmpty(t, text, "%s: %s is empty", path, key)
			}

			keys := slices.Sorted(maps.Keys(dict))
			if i == 0 {
				first = keys
				continue
			}
			require.Equal(t, first, keys, "the languages of %s name different keys", pkg)
		}
	}
}
