# Roadmap and backlog

## P0 — correctness and safety

- [x] Define versioned pool-instance identity from socket, configuration path,
  and section name.
- [x] Resolve status and ping by instance ID; reject ambiguous legacy names.
- [x] Add `{#POOL_ID}` and migrate the template while retaining display and
  filtering macros.
- [x] Add duplicate-name fixtures and collision and stability tests.
- [x] Correctly parse and query both Unix and TCP FastCGI listeners.
- [x] Audit socket permissions, ACL failures, configuration readability, and
  partial discovery.
- [x] Define and test `ondemand` semantics.

## P1 — engineering quality

- [ ] Refactor discovery behind interfaces and remove direct `ps` parsing from
  core logic.
- [ ] Detect PHP executable, version, and master PID without making PID the
  stable identity.
- [ ] Add unit, integration, race, and end-to-end Agent 2 tests.
- [ ] Refresh pool data safely when configurations or processes change.
- [ ] Improve error taxonomy, diagnostics, timeouts, and deterministic output.
- [x] Establish CI for supported Linux architectures.
- [ ] Build a verified compatibility matrix for Agent 2, PHP-FPM, operating
  systems, and architectures.

## P2 — delivery and operations

- [ ] Produce release archives, checksums, packages, sample configurations, and
  uninstall and rollback instructions.
- [ ] Add SBOM or provenance generation, dependency updates, and vulnerability
  scanning to the release process.
- [ ] Validate the Zabbix 7.0 template import, triggers, graphs, and upgrade
  behavior on Server 7.0 and the newest supported 7.x server.
- [ ] Document SELinux, AppArmor, systemd hardening, and container or namespace
  limitations.
- [ ] Benchmark discovery and polling on hosts with many pools.

## Exit criteria for 1.0

All P0 items are complete, compatibility claims are backed by tests, no
ambiguous lookup path remains, the security model is documented, artifacts are
reproducible, and soak tests pass on a representative multi-version host.

## 1.0.0-rc.1 release gate status

The code, templates, version metadata, CI, release archives, checksums, and
maintainer procedure are prepared for `v1.0.0-rc.1`. The release-candidate
commit must pass GitHub Actions, both templates must be imported from its
snapshot archive, and the final real-host smoke/soak result must be recorded
before the stable `v1.0.0` tag. These are release operations, not grounds for
broader compatibility claims.
