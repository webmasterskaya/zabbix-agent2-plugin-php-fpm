# Context and requirements

## Target environment

The plugin targets hosts running multiple PHP versions and PHP-FPM services.
Each service may have several pools, pools may run under different Unix users,
and pool names may repeat between versions, as commonly happens with `[www]`.

Monitoring must discover every **pool instance**, not merely every distinct pool
name, and collect status, ping, and resource data through Zabbix Agent 2 without
requiring a web server.

## Project identity

PHP-FPM Agent 2 Plugin is an independent project maintained at
[`webmasterskaya/zabbix-agent2-plugin-php-fpm`](https://github.com/webmasterskaya/zabbix-agent2-plugin-php-fpm).
It has its own pool identity model, item keys, Zabbix template, test suite, and
release process.

The initial idea was informed by
[`lsgalves/zabbix-agent2-plugin-phpfpm`](https://github.com/lsgalves/zabbix-agent2-plugin-phpfpm),
which demonstrated external Agent 2 integration and direct discovery of PHP-FPM
pools. This acknowledgment records inspiration and technical history.

## Functional requirements

1. Discover every running or configured pool instance with a stable identity.
2. Preserve the pool name, listener, configuration path, PHP version, and
   master PID as separate attributes when available.
3. Address status, ping, and resources by instance ID rather than name alone.
4. Support duplicate names across versions and master processes.
5. Support Unix-domain and TCP listeners with explicit parsing and validation.
6. Keep LLD macros and item keys stable across rediscovery.
7. Operate with least privilege and document socket ACL and group alternatives.
8. Degrade predictably for `ondemand`, stale configurations, inaccessible
   sockets, and partial discovery.

## Production-ready criteria

- deterministic identity with collision and stability tests;
- no silent selection of the first duplicate pool;
- unit, integration, race, and end-to-end Agent 2 tests;
- bounded timeouts, useful errors, and safe logging;
- a verified compatibility matrix for Agent 2, PHP-FPM, operating systems,
  architectures, and listener modes;
- reproducible builds, checksums, release archives, and a provenance decision;
- a tested Zabbix template and LLD upgrade lifecycle;
- documented security model, installation, rollback, and troubleshooting;
- successful soak testing on a representative multi-version host.

## Requires verification

- exact external-plugin protocol compatibility by Agent 2 release;
- TCP FastCGI behavior across supported configurations;
- refresh behavior when pools change while Agent 2 is running;
- supported PHP-FPM configuration grammar, includes, variables, and distro
  layouts.
