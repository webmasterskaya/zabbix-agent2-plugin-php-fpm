# Linux P0 validation runbook

This runbook exercises the completed P0 behavior on a Linux host with multiple
PHP-FPM instances and Zabbix Agent 2. It is a reproducible test procedure, not a
claim of distribution compatibility. Run it during a maintenance window. The
example uses Remi-style PHP 8.4 paths and creates three temporary pools without
modifying existing pool files; adapt every path and service name to the target
system.

## 1. Identify the installed paths

Confirm the service, executable, main configuration, pool directory, and runtime
directory. Typical Remi paths are shown below:

```sh
systemctl status php84-php-fpm --no-pager
systemctl cat php84-php-fpm | grep -E 'ExecStart|ExecReload'

PHP_FPM_SERVICE=php84-php-fpm
PHP_FPM_BIN=/opt/remi/php84/root/usr/sbin/php-fpm
PHP_FPM_CONFIG=/etc/opt/remi/php84/php-fpm.conf
POOL_DIR=/etc/opt/remi/php84/php-fpm.d
RUN_DIR=/var/opt/remi/php84/run/php-fpm
```

Adjust these values if the installed package uses different paths. Verify that
the intended pool worker user exists; `apache` is common with the example
package layout:

```sh
id apache
```

Use an existing unprivileged account instead if necessary.

## 2. Download and install the release

Select a published version from the project's
[Releases](https://github.com/webmasterskaya/zabbix-agent2-plugin-php-fpm/releases)
page. The example selects `v1.0.0-rc.1`. On the target host, set the version
without the leading `v`, download the archive for the detected architecture,
and verify its checksum:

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
```

Back up the installed binary if one already exists, then install the verified
release artifact:

```sh
test ! -e /usr/local/libexec/zabbix/phpfpm || \
  cp -a /usr/local/libexec/zabbix/phpfpm \
  /root/phpfpm.before-p0-validation

install -D -m 0755 "${INSTALL_TMP}/phpfpm" \
  /usr/local/libexec/zabbix/phpfpm
install -D -m 0644 "${INSTALL_TMP}/phpfpm.conf" \
  /etc/zabbix/zabbix_agent2.d/plugins.d/phpfpm.conf
```

Ensure the Agent 2 plugin configuration contains:

```ini
Plugins.PHPFPM.System.Path=/usr/local/libexec/zabbix/phpfpm
Plugins.PHPFPM.Timeout=5
```

Confirm that its directory is included:

```sh
grep -E '^[[:space:]]*Include=' /etc/zabbix/zabbix_agent2.conf
```

## 3. Create isolated P0 test pools

Create `$POOL_DIR/p0-unix.conf`:

```ini
[p0-unix]
user = apache
group = apache
listen = /var/opt/remi/php84/run/php-fpm/p0-unix
listen.acl_users = zabbix
pm = dynamic
pm.max_children = 2
pm.start_servers = 1
pm.min_spare_servers = 1
pm.max_spare_servers = 1
pm.status_path = /p0-status
ping.path = /p0-ping
ping.response = alive
```

The socket intentionally has no `.sock` suffix. This verifies that listener
classification no longer depends on a filename extension.

Create `$POOL_DIR/p0-tcp.conf`:

```ini
[p0-tcp]
user = apache
group = apache
listen = 127.0.0.1:19084
listen.allowed_clients = 127.0.0.1
pm = dynamic
pm.max_children = 2
pm.start_servers = 1
pm.min_spare_servers = 1
pm.max_spare_servers = 1
pm.status_path = /p0-status
ping.path = /p0-ping
ping.response = alive
```

Create `$POOL_DIR/p0-ondemand.conf`:

```ini
[p0-ondemand]
user = apache
group = apache
listen = /var/opt/remi/php84/run/php-fpm/p0-ondemand.sock
listen.acl_users = zabbix
pm = ondemand
pm.max_children = 2
pm.process_idle_timeout = 5s
pm.status_path = /p0-status
ping.path = /p0-ping
ping.response = alive
```

If the selected worker account is not `apache`, replace both `user` and `group`
before continuing.

Validate and reload PHP-FPM:

```sh
"$PHP_FPM_BIN" -t --fpm-config "$PHP_FPM_CONFIG"
systemctl reload "$PHP_FPM_SERVICE"
systemctl status "$PHP_FPM_SERVICE" --no-pager
ss -ltnp | grep ':19084'
```

## 4. Restart Agent 2 and inspect discovery

```sh
systemctl restart zabbix-agent2
journalctl -u zabbix-agent2 -n 100 --no-pager

sudo -u zabbix zabbix_agent2 \
  -c /etc/zabbix/zabbix_agent2.conf \
  -t 'phpfpm.pool.discovery'
```

Expected discovery records:

| Pool | `{#LISTEN_TYPE}` | `{#PROCESS_MANAGER}` | Paths |
|---|---:|---|---|
| `p0-unix` | `0` | `dynamic` | `/p0-status`, `/p0-ping` |
| `p0-tcp` | `1` | `dynamic` | `/p0-status`, `/p0-ping` |
| `p0-ondemand` | `0` | `ondemand` | `/p0-status`, `/p0-ping` |

Every record must also contain a distinct `{#POOL_ID}`. Copy the three IDs from
the output for the following checks:

```sh
UNIX_ID='v1-replace-from-discovery'
TCP_ID='v1-replace-from-discovery'
ONDEMAND_ID='v1-replace-from-discovery'
```

## 5. Validate Unix and TCP FastCGI

Run all checks through Agent 2 as its service account:

```sh
sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t "phpfpm.pool.status[$UNIX_ID]"
sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t "phpfpm.pool.ping[$UNIX_ID]"
sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t "phpfpm.pool.resources[$UNIX_ID]"

sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t "phpfpm.pool.status[$TCP_ID]"
sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t "phpfpm.pool.ping[$TCP_ID]"
sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t "phpfpm.pool.resources[$TCP_ID]"
```

Expected results:

- status is a JSON object whose `pool` is `p0-unix` or `p0-tcp`;
- ping is `1` even though the configured reply is the custom value `alive`;
- resources is JSON with CPU, memory, process count, and PHP version;
- TCP succeeds without an nginx or Apache status location.

## 6. Validate partial discovery and permission diagnostics

PHP-FPM has already loaded the test configuration, so temporarily make one
included pool file unreadable to the `zabbix` account:

```sh
chmod 0600 "$POOL_DIR/p0-unix.conf"

# Confirm that this is a real permission failure for the account running Agent 2.
sudo -u zabbix test -r "$POOL_DIR/p0-unix.conf"; echo $?

sudo -u zabbix zabbix_agent2 \
  -c /etc/zabbix/zabbix_agent2.conf \
  -t 'phpfpm.pool.discovery'
```

The `test -r` command must print `1`. The one-shot `zabbix_agent2 -t` process is
separate from the systemd service: its warnings are not written to the journal
of the already running `zabbix-agent2.service`. Use an active discovery check
from the linked template to validate service logging. If the host is not linked
yet, finish the functional partial-discovery check now and repeat this log check
after section 8.

```sh
TEST_STARTED="$(date --iso-8601=seconds)"
systemctl restart zabbix-agent2

# With ForceActiveChecksOnStart=1, the linked active discovery item runs after
# the agent retrieves its active-check configuration from the server/proxy.

# Determine whether this installation logs to a file or to the system logger.
grep -E '^[[:space:]]*(LogType|LogFile|DebugLevel)=' \
  /etc/zabbix/zabbix_agent2.conf

# Use this when LogType=system (or when LogType is not set and systemd captures
# the Agent 2 output):
journalctl -u zabbix-agent2 --since "$TEST_STARTED" --no-pager | grep -Ei \
  'p0-unix\.conf|permission denied|PHP-FPM discovery'

# Use the configured LogFile instead when LogType=file. A common package
# configuration uses this destination:
grep -Ei 'p0-unix\.conf|permission denied|PHP-FPM discovery' \
  /var/log/zabbix/zabbix_agent2.log | tail -n 20
```

Do not use `zabbix_agent2 -t` as the service-log trigger because it executes the
check in a separate process. Inspect the configured `LogFile`, rather than
journald, when `LogType=file`.

Expected behavior:

- discovery remains supported;
- readable pools remain in the JSON result;
- `p0-unix` may be absent while its configuration is unreadable;
- the service-side check logs a warning naming `p0-unix.conf`.

The same warning may be logged twice: once while the external plugin is being
configured and once when the discovery key is executed. This is expected and
does not indicate that discovery ran twice unexpectedly.

Restore readability before any PHP-FPM reload:

```sh
chmod 0644 "$POOL_DIR/p0-unix.conf"
```

Now remove the runtime ACL from the Unix socket without changing its
configuration:

```sh
setfacl -x u:zabbix "$RUN_DIR/p0-unix"
sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t "phpfpm.pool.status[$UNIX_ID]"
```

The status item must become unsupported with an error containing the pool name,
socket path, configuration path, and `permission denied`. Discovery must still
return the pool.

A graceful PHP-FPM reload can inherit the already-open listening socket. In
that case it preserves the socket inode and does not restore an ACL that was
removed manually. Restore the ACL directly for this non-disruptive test:

```sh
setfacl -m u:zabbix:rw- "$RUN_DIR/p0-unix"
getfacl "$RUN_DIR/p0-unix"

sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t "phpfpm.pool.status[$UNIX_ID]"
```

Alternatively, a full `systemctl restart "$PHP_FPM_SERVICE"` recreates the
socket from `listen.acl_users`, but it disrupts every pool in that PHP-FPM
instance and should only be used here when that is acceptable.

## 7. Validate `ondemand` semantics

Wait for any worker created during reload to exit:

```sh
sleep 7
pgrep -af 'php-fpm: pool p0-ondemand' || true
```

Run discovery twice before status polling. The pool must be present with the
same `{#POOL_ID}` even when no worker exists:

```sh
sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t 'phpfpm.pool.discovery'
sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t 'phpfpm.pool.discovery'
```

Querying status is expected to create a worker:

```sh
sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t "phpfpm.pool.status[$ONDEMAND_ID]"
pgrep -af 'php-fpm: pool p0-ondemand'

sleep 7
pgrep -af 'php-fpm: pool p0-ondemand' || true

sudo -u zabbix zabbix_agent2 -c /etc/zabbix/zabbix_agent2.conf \
  -t 'phpfpm.pool.discovery'
```

Expected behavior:

- discovery does not require a worker;
- status can start a worker;
- the worker exits after the idle timeout;
- discovery still returns the original `{#POOL_ID}`;
- resource metrics describe workers visible after the monitoring request, not
  the zero-worker state before that request.

## 8. Validate the Zabbix template

If the Linux host is not registered yet, create an enabled frontend host
and configure Agent 2 active checks. `Hostname` is case-sensitive and must
match the frontend host name exactly:

```ini
Hostname=s1
ServerActive=ZABBIX_SERVER_OR_PROXY:10051
ForceActiveChecksOnStart=1
TLSConnect=psk
TLSAccept=psk
TLSPSKIdentity=s1-agent2-psk
TLSPSKFile=/etc/zabbix/zabbix_agent2.psk
```

In the host **Encryption** tab, set **Connections from host** to **PSK** and use
the same identity and key. Permit outbound TCP/10051 from the monitored host
and restrict inbound TCP/10051 on the server or proxy to expected source
networks. Port 10050 is not required by this template. The complete procedure
is documented in [INSTALL.md](INSTALL.md#secure-active-checks-with-psk).

Import `template_php-fpm_agent2_plugin_active.yaml` into Zabbix Server 7.0 and
link `PHP-FPM Agent 2 Plugin Active` to the host. Restart Agent 2 with
`ForceActiveChecksOnStart=1`, or wait for its active-check refresh and LLD
interval, then verify that all three test pools create items, triggers, and
graphs.

To validate passive mode instead, import
`template_php-fpm_agent2_plugin.yaml`, link `PHP-FPM Agent 2 Plugin`, and follow
the passive PSK and TCP/10050 procedure in [INSTALL.md](INSTALL.md#secure-passive-checks-with-psk).
Never link both variants to the same host because their item keys match.

Check that:

- duplicate names from existing PHP versions remain separate by `{#POOL_ID}`;
- duplicate names are visibly distinguishable because generated item, trigger,
  and graph names include `{#LISTEN}`;
- status and resource master items are supported;
- Start time receives a Unix timestamp;
- ping shows `Up`;
- CPU is `0` on its first sample and changes after a later sample;
- no raw full-status value is stored in history.

## 9. Cleanup and rollback

Remove only the three test files created by this runbook:

```sh
rm -f \
  "$POOL_DIR/p0-unix.conf" \
  "$POOL_DIR/p0-tcp.conf" \
  "$POOL_DIR/p0-ondemand.conf"

"$PHP_FPM_BIN" -t --fpm-config "$PHP_FPM_CONFIG"
systemctl reload "$PHP_FPM_SERVICE"
```

If the new plugin must be rolled back:

```sh
test ! -e /root/phpfpm.before-p0-validation || \
  install -m 0755 /root/phpfpm.before-p0-validation \
  /usr/local/libexec/zabbix/phpfpm
systemctl restart zabbix-agent2
```

Retain the discovery JSON, Agent 2 logs, Zabbix versions, PHP-FPM versions, and
the output of each check as validation evidence. Redact customer pool names and
paths before attaching results to a public issue.
