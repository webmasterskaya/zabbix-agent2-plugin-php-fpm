# PHP-FPM Agent 2 Plugin

An external Zabbix Agent 2 plugin for automatic discovery and monitoring of
PHP-FPM pool instances.

The plugin is designed for hosts running multiple PHP versions, multiple
PHP-FPM services, and pools owned by different Unix users. Pools with identical
names are treated as separate instances and addressed through a stable
`{#POOL_ID}`.

Most metrics for a pool are collected in two bulk requests and then extracted
by dependent items in Zabbix:

- `phpfpm.pool.status[POOL_ID]` returns PHP-FPM status data;
- `phpfpm.pool.resources[POOL_ID]` returns aggregated Linux process resources.

The plugin connects directly to PHP-FPM. Nginx, Apache, and an HTTP status
location are not required.

> **Status:** `v1.0.0-rc.1` release candidate. The correctness and safety
> baseline is implemented and covered by automated tests and real-host
> validation. Support claims remain limited to the documented validation
> snapshot; the broader OS, PHP, Agent 2, and architecture matrix continues to
> expand.

## Features

- discovers multiple PHP-FPM versions and pools on one host;
- distinguishes identical pool names using a deterministic `{#POOL_ID}`;
- collects status, ping, CPU, memory, process count, and PHP version per pool;
- works directly with PHP-FPM Unix and TCP FastCGI listeners;
- supports least-privilege socket access for the `zabbix` user;
- uses active Agent 2 template items, requiring no inbound monitoring port on
  the monitored host;
- rejects ambiguous pool-name lookups instead of selecting an arbitrary pool;
- ships a Zabbix 7.0 template with LLD, dependent items, triggers, value maps,
  and graph prototypes;
- builds Linux amd64 and arm64 release artifacts.

## Requirements

- Zabbix Server 7.0 or newer for importing the bundled template;
- Zabbix Agent 2 with external loadable-plugin support;
- Linux for `/proc`-based CPU and memory metrics;
- PHP-FPM status and ping endpoints enabled for every monitored pool;
- permission for the `zabbix` account to read PHP-FPM configuration files and
  connect to the pool sockets;
- `ps` available to the Agent 2 service account;
- `curl`, `tar`, and `sha256sum` for the release installation shown below.

The Zabbix Server imports the YAML template. Agent 2 loads the plugin binary.
Their versions therefore have separate compatibility requirements.

## Current validation snapshot

The following environment has been exercised manually; it is not yet a full
support matrix:

| Component | Validated value |
|---|---|
| Zabbix Server | 7.0.27 |
| Zabbix Agent 2 | 7.4.12 |
| PHP-FPM | 7.4, 8.2, and 8.4 discovered |
| Listener | Unix sockets and direct TCP FastCGI |
| Architecture | Linux amd64 build |

## Installation

### 1. Download a release

```sh
VERSION='1.0.0-rc.1'
case "$(uname -m)" in
  x86_64) RELEASE_ARCH='x86_64' ;;
  aarch64|arm64) RELEASE_ARCH='arm64' ;;
  *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

RELEASE_NAME="zabbix-agent2-plugin-php-fpm_${VERSION}_Linux_${RELEASE_ARCH}"
RELEASE_URL="https://github.com/webmasterskaya/zabbix-agent2-plugin-php-fpm/releases/download/v${VERSION}"
INSTALL_TMP="$(mktemp -d)"

curl -fL "${RELEASE_URL}/${RELEASE_NAME}.tar.gz" \
  -o "${INSTALL_TMP}/${RELEASE_NAME}.tar.gz"
curl -fL "${RELEASE_URL}/checksums.txt" \
  -o "${INSTALL_TMP}/checksums.txt"

(cd "${INSTALL_TMP}" && sha256sum --ignore-missing -c checksums.txt)
tar -xzf "${INSTALL_TMP}/${RELEASE_NAME}.tar.gz" -C "${INSTALL_TMP}"
"${INSTALL_TMP}/phpfpm" -V
```

The command selects `v1.0.0-rc.1`. To install another version, replace the
value with a version published on the
[Releases](https://github.com/webmasterskaya/zabbix-agent2-plugin-php-fpm/releases)
page. Release archives are provided for Linux `x86_64` and `arm64`; Go and a
local copy of the repository are not required.

Install the executable and the bundled Agent 2 configuration:

```sh
sudo install -D -m 0755 "${INSTALL_TMP}/phpfpm" \
  /usr/local/libexec/zabbix/phpfpm
sudo install -D -m 0644 "${INSTALL_TMP}/phpfpm.conf" \
  /etc/zabbix/zabbix_agent2.d/plugins.d/phpfpm.conf
```

### 2. Configure Zabbix Agent 2

The preceding command uses a common package layout. Confirm that the selected
configuration directory is included by `zabbix_agent2.conf`, then verify the
executable path in the installed file:

```ini
Plugins.PHPFPM.System.Path=/usr/local/libexec/zabbix/phpfpm
Plugins.PHPFPM.Timeout=5
```

Confirm the actual include paths on the target host:

```sh
grep -E '^[[:space:]]*Include=' /etc/zabbix/zabbix_agent2.conf
```

### 3. Configure every PHP-FPM pool

Enable status and ping. The plugin reads these paths and the expected ping reply
from each pool configuration:

```ini
pm.status_path = /status
ping.path = /ping
ping.response = pong
```

For a Unix socket, grant the Agent 2 account access. On PHP-FPM builds with ACL
support, the preferred configuration is:

```ini
listen.acl_users = zabbix
```

If the pool already has an ACL list, add `zabbix` without removing existing
users. A dedicated group with `listen.mode = 0660` is another option. Do not run
Agent 2 as root merely to access PHP-FPM sockets.

### 4. Validate and reload PHP-FPM

Executable and service names differ by distribution and PHP version. Validate
the relevant configuration before reloading it:

```sh
php-fpm -t
sudo systemctl reload php-fpm
```

Versioned packages may use commands such as `php-fpm8.2`, `php8.2-fpm`, or
`php82-php-fpm`. Use the executable and systemd unit installed on the host.

Inspect the resulting socket and its parent directories:

```sh
getfacl /run/php/example.sock
namei -l /run/php/example.sock
```

Access to a Unix socket also requires execute permission on every parent
directory.

### 5. Restart Agent 2 and run smoke tests

```sh
sudo systemctl restart zabbix-agent2
sudo journalctl -u zabbix-agent2 -n 100 --no-pager

sudo -u zabbix zabbix_agent2 \
  -c /etc/zabbix/zabbix_agent2.conf \
  -t 'phpfpm.pool.list'

sudo -u zabbix zabbix_agent2 \
  -c /etc/zabbix/zabbix_agent2.conf \
  -t 'phpfpm.pool.discovery'
```

Parameterless keys do not take empty brackets. For example,
`phpfpm.pool.discovery[]` is invalid and produces `Too many parameters`.

Copy a `{#POOL_ID}` from the discovery response and test the pool:

```sh
sudo -u zabbix zabbix_agent2 \
  -c /etc/zabbix/zabbix_agent2.conf \
  -t 'phpfpm.pool.status[POOL_ID]'

sudo -u zabbix zabbix_agent2 \
  -c /etc/zabbix/zabbix_agent2.conf \
  -t 'phpfpm.pool.ping[POOL_ID]'

sudo -u zabbix zabbix_agent2 \
  -c /etc/zabbix/zabbix_agent2.conf \
  -t 'phpfpm.pool.resources[POOL_ID]'
```

### 6. Import and link the template

Both files use the Zabbix 7.0 export schema and the same plugin keys:

| File | Template | Direction |
|---|---|---|
| [template_php-fpm_agent2_plugin.yaml](template_php-fpm_agent2_plugin.yaml) | `PHP-FPM Agent 2 Plugin` | Passive: server/proxy connects to Agent 2 on TCP/10050 |
| [template_php-fpm_agent2_plugin_active.yaml](template_php-fpm_agent2_plugin_active.yaml) | `PHP-FPM Agent 2 Plugin Active` | Active: Agent 2 connects to server/proxy on TCP/10051 |

Import either or both files, but link exactly one of these templates to a host;
their item keys intentionally match. Active checks are recommended for hosts
across the Internet because no inbound monitoring port is required on the
monitored host. Follow the matching PSK setup in [docs/INSTALL.md](docs/INSTALL.md).

## Plugin configuration

| Option | Description | Default |
|---|---|---|
| `Plugins.PHPFPM.System.Path` | Absolute path to the plugin executable. | Required |
| `Plugins.PHPFPM.Timeout` | Request timeout in seconds; allowed range is 1–30. | Agent global timeout |

## Plugin keys

Dots separate the `phpfpm`, `pool`, and operation hierarchy. Underscores are
used only inside compound metric names such as `listen_queue` and
`processes_active`. Pre-release forms such as `phpfpm.pool_status` are not
registered as compatibility aliases.

| Key | Description | Result |
|---|---|---|
| `phpfpm.pool.list` | Returns all discovered pools. | JSON array |
| `phpfpm.pool.discovery` | Returns data for Zabbix low-level discovery. | LLD JSON array |
| `phpfpm.pool.status[POOL_ID]` | Returns aggregate PHP-FPM status. | JSON object |
| `phpfpm.pool.status.full[POOL_ID]` | Returns full PHP-FPM status including worker records. | JSON object |
| `phpfpm.pool.ping[POOL_ID]` | Checks the pool ping endpoint. | `1` for up, `0` for an unexpected reply |
| `phpfpm.pool.resources[POOL_ID]` | Aggregates worker metrics from Linux `/proc`. | JSON object |

`POOL_ID` should normally be the `{#POOL_ID}` returned by discovery. A pool name
is accepted only when it is unique. If several PHP versions have a pool named
`www`, lookup by `www` fails as ambiguous.

The full-status key can contain request URI and script information. Use it for
diagnostics, restrict socket access, and avoid retaining its raw value in item
history.

## Low-level discovery macros

| Macro | Description |
|---|---|
| `{#POOL_ID}` | Stable versioned identifier used in item and trigger prototype keys. |
| `{#NAME}` | Human-readable PHP-FPM pool section name. |
| `{#LISTEN}` | Unix socket path or configured listener address. |
| `{#LISTEN_TYPE}` | Internal listener type discriminator. |
| `{#CONFIG_PATH}` | Configuration file from which the pool was discovered. |
| `{#STATUS_PATH}` | Configured PHP-FPM status path. |
| `{#PING_PATH}` | Configured PHP-FPM ping path. |
| `{#PROCESS_MANAGER}` | Configured process-manager mode. |

## Template macros

| Macro | Description | Default |
|---|---|---|
| `{$PHP_FPM.LLD.FILTER.POOL.MATCHES}` | Regular expression selecting pool names for discovery. | `.*` |
| `{$PHP_FPM.QUEUE.WARN.MAX}` | Queue utilization percentage that triggers a warning. | `80` |

## Template items discovered per pool

Raw bulk items have history disabled. Their dependent items retain history for
seven days by default. Generated item, trigger, event, and graph names include
both `{#NAME}` and `{#LISTEN}`. The listener is part of the display label because
pool names can repeat across PHP-FPM versions while live listeners cannot.

| Name | Type | Key |
|---|---|---|
| Get status | Agent 2 plugin | `phpfpm.pool.status[POOL_ID]` |
| Get resources | Agent 2 plugin | `phpfpm.pool.resources[POOL_ID]` |
| Ping | Agent 2 plugin | `phpfpm.pool.ping[POOL_ID]` |
| Accepted connections per second (`!requests/s`) | Dependent | `phpfpm.pool.conn_accepted.rate[POOL_ID]` |
| Listen queue | Dependent | `phpfpm.pool.listen_queue[POOL_ID]` |
| Listen queue, len | Dependent | `phpfpm.pool.listen_queue_len[POOL_ID]` |
| Listen queue, max | Dependent | `phpfpm.pool.listen_queue_max[POOL_ID]` |
| Queue usage | Calculated | `phpfpm.pool.queue_usage[POOL_ID]` |
| Max children reached | Dependent, change | `phpfpm.pool.max_children[POOL_ID]` |
| Slow requests | Dependent, change | `phpfpm.pool.slow_requests[POOL_ID]` |
| Pool name | Dependent | `phpfpm.pool.name[POOL_ID]` |
| Process manager | Dependent | `phpfpm.pool.process_manager[POOL_ID]` |
| Processes, active | Dependent | `phpfpm.pool.processes_active[POOL_ID]` |
| Processes, idle | Dependent | `phpfpm.pool.processes_idle[POOL_ID]` |
| Processes, max active | Dependent | `phpfpm.pool.processes_max_active[POOL_ID]` |
| Processes, total | Dependent | `phpfpm.pool.processes_total[POOL_ID]` |
| Number of running processes | Dependent | `phpfpm.pool.process_count[POOL_ID]` |
| Start time | Dependent | `phpfpm.pool.start_time[POOL_ID]` |
| Uptime | Dependent | `phpfpm.pool.uptime[POOL_ID]` |
| CPU utilization | Dependent | `phpfpm.pool.cpu[POOL_ID]` |
| Memory usage (code + data + stack) | Dependent | `phpfpm.pool.memory_size[POOL_ID]` |
| Memory usage (RSS) | Dependent | `phpfpm.pool.memory_rss[POOL_ID]` |
| Memory usage, % | Dependent | `phpfpm.pool.memory_percent[POOL_ID]` |
| Memory usage (VSize) | Dependent | `phpfpm.pool.memory_vsize[POOL_ID]` |
| Memory peak RSS (sum of worker HWM) | Dependent | `phpfpm.pool.memory_hwm[POOL_ID]` |
| PHP version | Dependent | `phpfpm.pool.version[POOL_ID]` |

The accepted-connections rate is derived from PHP-FPM's cumulative
`accepted conn` counter. It includes the plugin's own status, full-status, and
ping FastCGI requests, so an otherwise idle pool has a small monitoring
baseline rather than a guaranteed zero rate.

## Trigger prototypes

| Trigger | Severity | Condition |
|---|---|---|
| Service is down | High | Ping is `0` or no ping data has arrived for three minutes. |
| Queue utilization is high | Warning | Queue usage remains above `{$PHP_FPM.QUEUE.WARN.MAX}` for 15 minutes. |
| Detected slow requests | Warning | Slow-request counter increases in the latest samples. |
| Failed to fetch info data | Information | No uptime data has arrived for 30 minutes. |
| Pool has been restarted | Information | Pool uptime is below ten minutes. |
| Manager changed | Information | Process-manager mode changes. |
| Version has changed | Information | Detected PHP version changes. |

Information triggers and the service-down trigger are configured for manual
close where appropriate in the bundled template.

## Graph prototypes

The template creates three graphs for every discovered pool:

- memory usage: RSS, VSize, and code + data + stack;
- active, idle, and total processes;
- listen queue and accepted connections per second.

## Known limitations

- `/proc` resource metrics are Linux-only.
- The first CPU resource sample is `0` because utilization requires two samples.
- Broader distribution and PHP-version coverage remains part of the support
  matrix work.
- If one master or included pool configuration is unreadable, discovery logs a
  warning and returns the remaining pools. Discovery fails when no usable pool
  configuration remains.
- Polling an `ondemand` pool can start a worker or refresh its idle timeout.
  Discovery remains stable because it uses the master configuration rather than
  worker presence.
- Process-resource collection can miss a worker that exits between the full
  status response and reading its `/proc` files.

## Troubleshooting

### `Too many parameters`

Remove `[]` from parameterless keys:

```sh
zabbix_agent2 -t 'phpfpm.pool.discovery'
zabbix_agent2 -t 'phpfpm.pool.list'
```

### `connect: permission denied`

Run the check as the service account and inspect both the socket ACL and parent
directories:

```sh
sudo -u zabbix zabbix_agent2 \
  -c /etc/zabbix/zabbix_agent2.conf \
  -t 'phpfpm.pool.status[POOL_ID]'
getfacl /path/to/pool.sock
namei -l /path/to/pool.sock
```

After changing `listen.acl_users`, reload the corresponding PHP-FPM service and
inspect the resulting ACL. A graceful reload may inherit an existing listening
socket instead of recreating it. If its ACL remains unchanged, restore the ACL
explicitly or perform a full PHP-FPM restart during a maintenance window.

### Pool name is ambiguous

Use `{#POOL_ID}` from `phpfpm.pool.discovery`. Pool names are display labels and
are not guaranteed to be unique across PHP versions.

### Plugin does not load

Check that `Plugins.PHPFPM.System.Path` is absolute, executable by the `zabbix`
user, and located in an included Agent 2 configuration file. Then inspect:

```sh
journalctl -u zabbix-agent2 -n 100 --no-pager
```

## Documentation

- [Installation details](docs/INSTALL.md)
- [Architecture](docs/ARCHITECTURE.md)
- [Testing strategy](docs/TESTING.md)
- [Roadmap](docs/ROADMAP.md)
- [Linux P0 validation runbook](docs/VALIDATION_LINUX.md)
- [Release process](docs/RELEASING.md)
- [Project context](docs/CONTEXT.md)
- [Contributing](CONTRIBUTING.md)

## Feedback

Report bugs and compatibility results through
[GitHub Issues](https://github.com/webmasterskaya/zabbix-agent2-plugin-php-fpm/issues).
Include Zabbix Server and Agent 2 versions, PHP-FPM version, architecture,
listener type, redacted discovery output, and relevant service logs.

## Acknowledgment

The initial idea was informed by
[`lsgalves/zabbix-agent2-plugin-phpfpm`](https://github.com/lsgalves/zabbix-agent2-plugin-phpfpm).
PHP-FPM Agent 2 Plugin is an independent project with its own identity model,
metrics, template, tests, and release process.

## License

Licensed under the Apache License 2.0. See [LICENSE](LICENSE) and
[NOTICE](NOTICE).
