# Architecture

## Data flow

1. Enumerate PHP-FPM master processes and pool configuration files.
2. Parse pool name, listener, listener type, and configuration path.
3. Derive a stable pool-instance identifier.
4. Emit LLD records keyed by that identifier.
5. Resolve status, ping, and process-resource requests by identifier.
6. Connect through the appropriate transport and validate the response.

The project ships two templates. The passive variant lets the server or proxy
request discovery and collector keys from Agent 2. The active variant schedules
the same keys as active checks, so the agent initiates the connection to the
server or proxy. Dependent and calculated prototypes are identical and are
processed by Zabbix from the collected values.

## Pool instance identity

A pool name is display metadata, not identity. Different PHP-FPM versions
commonly use the same section name. The current `{#POOL_ID}` is a versioned,
truncated SHA-256 digest of:

- canonical configuration path;
- pool section name;
- normalized listener.

Zabbix object names combine `{#NAME}` with `{#LISTEN}`. This retains the
human-readable pool name while exposing the unique runtime endpoint; item keys
use `{#POOL_ID}` and do not depend on the display label.

The ID has the form `v1-<digest>`. A master PID is deliberately excluded because
it changes on restart. PHP version and master PID remain useful discovery
metadata for a future schema revision, but must not become the sole identity.

Status, ping, and resource keys accept `{#POOL_ID}`. A pool name is retained as
a compatibility selector only when it matches exactly one instance. Duplicate
name lookup fails explicitly.

## LLD data

Discovery currently returns:

- `{#POOL_ID}` — stable opaque pool-instance identifier;
- `{#NAME}` — PHP-FPM section name;
- `{#LISTEN}` — socket path or network listener;
- `{#LISTEN_TYPE}` — transport discriminator;
- `{#CONFIG_PATH}` — source pool configuration file.
- `{#STATUS_PATH}` — configured `pm.status_path` value.
- `{#PING_PATH}` — configured `ping.path` value.
- `{#PROCESS_MANAGER}` — configured `pm` mode, including `ondemand`.

Changing an existing macro or the ID input set requires an explicit migration
plan because it can recreate discovered Zabbix entities.

## Status and resources

`phpfpm.pool.status` returns the standard JSON status fields used by dependent
items. `phpfpm.pool.status.full` preserves the full JSON response for diagnostics
and process discovery. `phpfpm.pool.resources` correlates full-status worker PIDs
with Linux `/proc` data to produce per-pool CPU, memory, process count, and PHP
version metrics.

Full status can contain request URI and script information. It should be polled
sparingly and should not retain history unless diagnostics require it.

## Transport

Unix and TCP listeners are queried directly through FastCGI. Numeric ports,
IPv4, bracketed IPv6, hostnames, absolute Unix paths, and relative Unix paths
with a pool prefix are normalized before use. Wildcard TCP bind addresses are
converted to loopback addresses for monitoring. TCP PHP-FPM listeners are not
treated as HTTP status proxies. Requests have bounded timeouts and response
size limits, and errors include pool, listener, and configuration context.

## Permissions

Preferred access order:

1. socket ACL granting access only to the `zabbix` user;
2. a dedicated shared group with restrictive socket mode;
3. explicitly configured loopback TCP access protected by firewall policy.

Agent 2 should not run as root. Discovery preserves valid results when another
master or included pool configuration is unreadable and writes a warning to the
Agent 2 log. If every configuration is unusable, discovery fails instead of
returning a misleading empty result. Socket connection errors affect only the
requested pool and include diagnostic context.

## Refresh and concurrency

The current implementation refreshes pool discovery for status, ping, and
resource requests. Results are deduplicated by `{#POOL_ID}` and sorted
deterministically. Registry caching and immutable snapshots remain areas for
further performance hardening and race testing.

## `ondemand` semantics

Discovery is based on the PHP-FPM master process and pool configuration, not on
worker processes. An `ondemand` pool is therefore discovered while it has zero
workers, and its `{#POOL_ID}` remains stable as workers start and exit.

A status, ping, or resource request is itself work for the pool and can start a
worker or refresh its idle timeout. Resource metrics represent workers visible
after the full-status request. Monitoring cannot use the same endpoint to prove
that the pool had zero workers immediately before that request. This observer
effect is expected and must be considered when choosing polling intervals.
