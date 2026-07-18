# Changelog

All notable changes to PHP-FPM Agent 2 Plugin are documented here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and the project intends to follow [Semantic Versioning](https://semver.org/).

## [1.0.0-rc.1] - 2026-07-18

### Added

- Automatic discovery of PHP-FPM pool instances.
- Stable versioned `{#POOL_ID}` derived from configuration path, pool name, and
  listener.
- Status, ping, and full-status metrics addressed by pool instance ID.
- Per-pool Linux CPU, RSS, memory breakdown, worker count, and PHP version.
- `memory peak` support in the regular status response.
- Unit tests for ID stability, duplicate-name rejection, selector compatibility,
  and process resources.
- Zabbix template named `PHP-FPM Agent 2 Plugin` targeting the 7.0 export schema.
- CI and GoReleaser configuration for Linux amd64 and arm64 artifacts.
- Direct FastCGI transport over Unix and TCP listeners with normalized IPv4,
  IPv6, hostname, numeric-port, and Unix-path forms.
- Discovery macros for status path, ping path, and process-manager mode.
- Partial discovery with warnings when individual master or included pool
  configurations cannot be read.
- Defined and tested discovery semantics for idle `ondemand` pools.

### Changed

- Public plugin keys now follow a consistent dotted hierarchy:
  `phpfpm.pool.list`, `phpfpm.pool.discovery`, `phpfpm.pool.status`,
  `phpfpm.pool.status.full`, `phpfpm.pool.ping`, and
  `phpfpm.pool.resources`. Pre-release underscore-form keys are not retained as
  aliases.
- Status and ping refresh discovery data for each request.
- A legacy pool name is accepted only when it identifies exactly one instance.
- Ping returns an explicit string value of `0` or `1`.
- Unix and TCP FastCGI status requests explicitly request JSON.
- Status and ping paths and the expected ping response are read from each pool
  configuration.
- Template item keys use `{#POOL_ID}`. Item, trigger, event, and graph names use
  both `{#NAME}` and `{#LISTEN}` so duplicate pool names remain distinguishable
  in the Zabbix UI.
- Separate passive and active Zabbix templates are shipped with independent
  UUIDs. The active variant requires no inbound TCP/10050 access on monitored
  hosts; both variants use the same plugin binary and item keys.
- Host-wide CPU and memory items are replaced by per-pool resource prototypes.
- Queue utilization is calculated per pool.
- The README now documents requirements, validated versions, installation,
  plugin keys, discovery and template macros, items, triggers, graphs,
  limitations, and troubleshooting.
- User installation now downloads and verifies a prebuilt GitHub Release
  archive. Cloning the repository and installing Go are reserved for developer
  workflows.

### Fixed

- Active-template object identifiers are valid UUIDv4 values accepted by the
  Zabbix 7.0 template importer. Automated tests now validate UUID version,
  variant, and uniqueness in both bundled templates.
- Accepted-connections rate uses `!requests/s` instead of the time unit `s`, so
  Zabbix no longer renders fractional request rates as milliseconds.
- Listen-queue depth no longer uses the time unit `s`; it is a connection count.
- Start-time preprocessing in the Zabbix template now uses JSONPath instead of
  XMLPath for the JSON status response.
- PHP-FPM responses beginning with `X-Powered-By` are no longer rejected as an
  invalid HTTP status. The FastCGI client exposes these CGI headers through an
  HTTP-compatible response structure with a zero status code.
- PHP version collection falls back to the FastCGI `X-Powered-By` value when
  `/proc/PID/exe` cannot be resolved or executed by the `zabbix` account.

### Known limitations

- The supported OS, PHP, Agent 2, and listener compatibility matrix still
  requires broader host validation.
