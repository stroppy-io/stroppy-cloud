# CockroachDB, YDB and Picodata packs

`stroppy/cockroach@v0` uses stock or auto tuning and the `crdb` Stroppy driver.
One node starts on its own. An odd cluster starts its nodes, then runs the
initialization job. HAProxy, if selected, starts after that job succeeds.
The data volume per node includes its share of up to three copies.
Auto tuning synchronizes clocks with Chrony on new disposable machines. It
sets store and memory limits, waits for ready peers and full replication,
and uses HTTP health checks on the proxy.

`stroppy/ydb@v0` uses stock or auto tuning and plain gRPC. Storage and compute run
on separate machines. `none` uses one storage node; `block-4-2` needs at
least eight. `mirror-3-dc` spreads those roles over three physical YC zones
and writes one static storage ring per datacenter. It needs at least nine
storage nodes, with a count divisible by three. Admission and provisioning
use the same physical zones and subnet demand. Storage creates sparse PDisk
files on a platform volume. The initialization job initializes blob storage
and creates the database before compute starts. Auto tuning configures
actor threads, memory, storage groups, kernel settings and memlock on a
disposable stand. Use the separate managed YDB package for managed resources.

`stroppy/ydb-managed@v0` has fixed-size dedicated and serverless variants.
Admission accounts for managed capacity and dedicated zonal subnets; the
workflow uses the same provider settings. The Stroppy job requests an IAM
token using the selected provider profile on the agent, mounts a private
configuration file read-only and removes it on exit. Workflow inputs carry
only the name of the profile credential. The job must fit the issued
token lifetime. A package that can execute arbitrary commands on the same
host is not isolated from that host’s runtime token.

`stroppy/picodata@v0` deploys one stock-tuned instance per machine, with a
single tier, selectable replication factor and optional HAProxy. It runs as
the image's UID/GID 1000 and uses a directory owned by that user under the
platform data volume. The SQL settings service waits for the instance to be online before
applying the configured instruction limit. Auto tuning, multiple instances
per machine and multi-tier placement are not covered by this pack.

`internal/domain/compile/parity_distributed_test.go` checks stock stands
against the legacy compiler and checks unsupported modes before binding.
`TestLocalPicodataStockPackageConfig` starts the cached 26.1.3 image with the
package's configuration and verifies it reaches Online; it does not verify
cloud disk preparation or a full benchmark.
