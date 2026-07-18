# Installation and verification

Paths differ by distribution; verify the active `Include=` directives in
`zabbix_agent2.conf` before installation.

## Download the release

Open the project's
[Releases](https://github.com/webmasterskaya/zabbix-agent2-plugin-php-fpm/releases)
page and select a published version. Release archives contain the plugin
binary, Agent 2 configuration, both Zabbix templates, documentation, license,
and notices.

The following commands download the appropriate Linux archive and verify it
against the published checksum. The example selects `v1.0.0-rc.1`; use a
version without the leading `v`:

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

Install the verified binary and bundled configuration:

```sh
sudo install -D -m 0755 "${INSTALL_TMP}/phpfpm" \
  /usr/local/libexec/zabbix/phpfpm
sudo install -D -m 0644 "${INSTALL_TMP}/phpfpm.conf" \
  /etc/zabbix/zabbix_agent2.d/plugins.d/phpfpm.conf
```

Go, Git, and a source checkout are not required for installation. Building
from source is a developer workflow documented in
[TESTING.md](TESTING.md) and [CONTRIBUTING.md](../CONTRIBUTING.md).

## Agent 2 configuration

The preceding command installs the configuration into a common package path.
If that directory is not included on the target system, install the same
bundled file into an active include directory instead. Its relevant settings
are:

```ini
Plugins.PHPFPM.System.Path=/usr/local/libexec/zabbix/phpfpm
Plugins.PHPFPM.Timeout=5
```

Check the actual include path:

```sh
grep -E '^[[:space:]]*Include=' /etc/zabbix/zabbix_agent2.conf
```

The exact include directory varies by Agent 2 package. The configured file must
be reachable through one of the active `Include=` patterns.

## Choose a template mode

The two templates share item keys and must not both be linked to the same host:

| Template | Mode | Network direction |
|---|---|---|
| `PHP-FPM Agent 2 Plugin` | Passive | Zabbix server/proxy to Agent 2 TCP/10050 |
| `PHP-FPM Agent 2 Plugin Active` | Active | Agent 2 to Zabbix server/proxy TCP/10051 |

Both templates use the same plugin binary. Importing both into one Zabbix
installation is supported because every template and nested object has an
independent UUID. Active mode is recommended for Internet-routed hosts.

## Secure active checks with PSK

The bundled template uses active Agent 2 items. The monitored host initiates an
outbound connection to the Zabbix server or proxy on TCP port 10051; it does
not require an inbound Agent 2 port. Generate a different key for each host and
keep it out of the repository and support logs:

```sh
umask 077
openssl rand -hex 32 > /etc/zabbix/zabbix_agent2.psk
chown root:zabbix /etc/zabbix/zabbix_agent2.psk
chmod 0640 /etc/zabbix/zabbix_agent2.psk
```

Configure the Agent 2 identity, active destination, and PSK:

```ini
Hostname=s1
ServerActive=ZABBIX_SERVER_OR_PROXY:10051
ForceActiveChecksOnStart=1
TLSConnect=psk
TLSAccept=psk
TLSPSKIdentity=s1-agent2-psk
TLSPSKFile=/etc/zabbix/zabbix_agent2.psk
```

In the host **Encryption** tab, set **Connections from host** to **PSK** and
enter the identical PSK identity and value. The frontend host name must match
`Hostname` exactly. If no passive items are used, remove or comment out
`Server`; Agent 2 then does not need to accept monitoring connections on port
10050. Permit the agent's outbound connection and restrict server/proxy port
10051 to the expected source networks.

## Secure passive checks with PSK

For the passive template, use the same PSK generation and file permissions but
configure the allowed server/proxy and incoming encryption instead:

```ini
Server=ZABBIX_SERVER_OR_PROXY_IP
Hostname=s1
TLSAccept=psk
TLSConnect=psk
TLSPSKIdentity=s1-agent2-psk
TLSPSKFile=/etc/zabbix/zabbix_agent2.psk
```

`TLSConnect=psk` is included because Agent 2 requires an explicit outbound TLS
mode when PSK parameters are configured, even if active checks are disabled.
Do not configure `ServerActive` for a passive-only host. In the frontend host
**Encryption** tab, set **Connections to host** to **PSK** and enter the same
identity and key. Restrict Agent 2 TCP/10050 to the server or proxy IP.

Test from the Zabbix server or proxy with a protected copy of the PSK:

```sh
zabbix_get -s AGENT_IP -p 10050 -k agent.ping \
  --tls-connect=psk \
  --tls-psk-identity='s1-agent2-psk' \
  --tls-psk-file=/root/s1-agent2.psk
```

## PHP-FPM pool configuration

For each monitored pool:

```ini
pm.status_path = /status
ping.path = /ping
ping.response = pong
listen.acl_users = zabbix
```

The plugin reads the status path, ping path, and ping response from each pool
configuration. For a TCP pool, use a loopback listener and restrict clients:

```ini
listen = 127.0.0.1:9000
listen.allowed_clients = 127.0.0.1
```

Reload the corresponding version-specific service, then inspect the real socket ACL:

```sh
getfacl /run/php/example.sock
namei -l /run/php/example.sock
```

A graceful reload may inherit an already-open listening socket, retaining its
current inode and ACL. If the configured ACL is not applied, restore it
explicitly or schedule a full restart of that PHP-FPM instance, then inspect it
again.

Socket connect permission also depends on parent-directory traversal
permissions. The definitive check is an Agent 2 status request as the `zabbix`
user. ACL behavior and service names vary by distro. Prefer a narrow ACL or
group; do not run Agent 2 as root.

## Start and inspect

```sh
sudo systemctl restart zabbix-agent2
sudo journalctl -u zabbix-agent2 -n 100 --no-pager
zabbix_agent2 -t 'phpfpm.pool.list'
zabbix_agent2 -t 'phpfpm.pool.discovery'
zabbix_agent2 -t 'phpfpm.pool.status[POOL_ID]'
zabbix_agent2 -t 'phpfpm.pool.status.full[POOL_ID]'
zabbix_agent2 -t 'phpfpm.pool.resources[POOL_ID]'
zabbix_agent2 -t 'phpfpm.pool.ping[POOL_ID]'
```

Read `POOL_ID` from the `{#POOL_ID}` macro returned by discovery. A unique legacy pool name remains accepted for compatibility, but a duplicate name is rejected explicitly rather than silently selecting the first pool.

The `_full` key includes per-process request URI and script information. Use it
for diagnostics, restrict access to the status endpoint, and avoid frequent
polling or long history retention.

For a complete Unix, TCP, permissions, partial-discovery, and `ondemand` test,
follow [VALIDATION_LINUX.md](VALIDATION_LINUX.md).

## Upgrade

Download and verify the new release before changing the running installation.
Keep the currently installed executable until the new one passes a version
check:

```sh
sudo cp -a /usr/local/libexec/zabbix/phpfpm \
  /usr/local/libexec/zabbix/phpfpm.before-upgrade
sudo install -m 0755 "${INSTALL_TMP}/phpfpm" \
  /usr/local/libexec/zabbix/phpfpm
/usr/local/libexec/zabbix/phpfpm -V
sudo systemctl restart zabbix-agent2
```

Reimport the matching active or passive template with **Update existing**.
Review the import summary before applying it and do not link both variants to
the same host.

## Rollback

If the new plugin does not load, restore the saved executable and restart Agent
2:

```sh
sudo install -m 0755 /usr/local/libexec/zabbix/phpfpm.before-upgrade \
  /usr/local/libexec/zabbix/phpfpm
sudo systemctl restart zabbix-agent2
```

Template changes are stored in Zabbix independently of the binary. Export or
back up the existing template before an upgrade if template rollback is
required.

## Uninstall

Unlink the template from monitored hosts before removing it in the Zabbix
frontend. Then stop Agent 2, remove only the plugin files installed by this
guide, and start Agent 2 again:

```sh
sudo systemctl stop zabbix-agent2
sudo rm -f /etc/zabbix/zabbix_agent2.d/plugins.d/phpfpm.conf
sudo rm -f /usr/local/libexec/zabbix/phpfpm
sudo systemctl start zabbix-agent2
```

If a different include path or executable path was selected during
installation, remove those exact files instead.

## What to capture

Save Agent 2/PHP-FPM versions, architecture, service logs, discovery JSON, pool configs with secrets removed, socket ownership/ACL, and results for each instance. Never paste private environment variables or credentials into an issue.
