# Testing strategy

## Developer checks

```sh
make fmt
make vet
make test
make build
./bin/phpfpm -V
```

## Required unit tests

- config include expansion and malformed/unreadable files;
- listener normalization for Unix, IPv4, IPv6, hostnames, and relative paths;
- unique ID stability and collision resistance;
- duplicate pool names across versions/configs/listeners;
- FastCGI status and ping parsing, timeouts, invalid JSON, and non-`pong` responses;
- LLD JSON shape, escaping, stable macros, and deterministic ordering;
- permission-denied and partial-discovery behavior;
- direct FastCGI routing over both `unix` and `tcp` networks;
- custom `pm.status_path`, `ping.path`, and `ping.response` values;
- discovery of an `ondemand` pool with no worker process and stable identity
  across repeated discovery;
- race tests for registry refresh and concurrent exports.

## Integration matrix

Run containers/VMs with at least two PHP-FPM versions where feasible, two `[www]` pools on different sockets, pools under different Unix users, Unix and TCP listeners, and `dynamic`, `static`, and `ondemand` modes.

For each supported Agent 2 release:

```sh
zabbix_agent2 -t 'phpfpm.pool.list'
zabbix_agent2 -t 'phpfpm.pool.discovery'
zabbix_agent2 -t 'phpfpm.pool.status[POOL_ID]'
zabbix_agent2 -t 'phpfpm.pool.status.full[POOL_ID]'
zabbix_agent2 -t 'phpfpm.pool.resources[POOL_ID]'
zabbix_agent2 -t 'phpfpm.pool.ping[POOL_ID]'
```

`POOL_ID` is the versioned ID emitted as `{#POOL_ID}`. Unique legacy names remain supported; duplicate legacy names must fail as ambiguous.

## Manual acceptance

1. LLD returns every instance, including duplicate names.
2. Every discovery row has a distinct stable ID.
3. Status/ping reaches the intended socket after reordering configuration files.
4. Restarting the master does not unnecessarily recreate Zabbix entities.
5. The `zabbix` account can connect, while unrelated users cannot.
6. Removing or disabling a pool follows documented LLD lifetime behavior.
7. An idle `ondemand` pool produces documented, non-misleading results.
8. A TCP pool is queried directly through FastCGI without nginx or Apache.
9. An unreadable pool include is logged and skipped while readable pools remain
   in LLD.
10. Both passive and active templates import into the same Zabbix installation
    without UUID conflicts; exactly one variant is linked to a test host.
11. Passive mode collects through TCP/10050, while active mode collects through
    the agent's outbound TCP/10051 connection with matching PSK settings.

## CI gates

The automated CI gates are formatting, module verification, vet, unit/race
tests, version and UUID consistency, YAML syntax, reproducible Linux `amd64`
and `arm64` cross-builds, and GoReleaser configuration validation. The template
export schema targets Zabbix Server 7.0.

Template import/upgrade tests, dependency vulnerability and license scanning,
and additional Zabbix versions remain release checks or backlog items. Import
testing must cover Server 7.0 before a stable release. Agent 2 compatibility is
tested separately because the agent does not import the template. Do not claim
compatibility beyond recorded results.
