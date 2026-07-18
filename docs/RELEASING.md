# Release process

This document is for project maintainers. Users install published archives as
described in [INSTALL.md](INSTALL.md); they do not need Go or a source checkout.

## Release gates

Before tagging a release candidate or stable release:

1. Keep `VERSION`, the constants in `main.go`, both template vendor versions,
   and the changelog release heading identical.
2. Confirm that the changelog date and contents describe the intended release.
3. Run the automated checks:

   ```sh
   make fmt
   make vet
   go test -race ./...
   ```

4. Run a clean local GoReleaser snapshot and inspect both archives:

   ```sh
   goreleaser check
   goreleaser release --snapshot --clean
   sha256sum dist/*.tar.gz
   ```

5. Import both bundled templates into a Zabbix 7.0 test installation. Link
   exactly one variant to a host and complete the relevant checks in
   [VALIDATION_LINUX.md](VALIDATION_LINUX.md).
6. Confirm that the GitHub Actions checks pass on the release commit. Download
   its `release-snapshot-*` workflow artifact and use those archives for the
   final manual import and smoke test.
7. Review the snapshot archives for `phpfpm`, `VERSION`, configuration,
   templates, documentation, `LICENSE`, and `NOTICE`.

## Tag and publish

The release workflow is triggered only by a `v*` tag. It rejects a tag whose
version does not exactly match `VERSION`. For the first public release, create
and push the initial release commit first:

```sh
git add --all
git commit -m "release: PHP-FPM Agent 2 Plugin v1.0.0-rc.1"
git push -u origin main
```

Wait for every CI job on `main` to pass. Review the commit on GitHub, then tag
that exact commit and publish only the tag:

```sh
git tag -a v1.0.0-rc.1 -m "PHP-FPM Agent 2 Plugin v1.0.0-rc.1"
git push origin v1.0.0-rc.1
```

GoReleaser creates Linux `x86_64` and `arm64` archives plus
`checksums.txt`. After the workflow completes, download the published files,
verify at least one archive against `checksums.txt`, and perform a clean-host
installation using [INSTALL.md](INSTALL.md).

## Post-release verification

- Confirm the release page contains two archives and `checksums.txt`.
- Confirm the archive names and download commands in the README still match.
- Run `phpfpm -V` from an installed release and verify `1.0.0-rc.1`.
- Import the templates from the published archive, not from the working tree.
- Open the release notes and documentation links from the GitHub release page.

Do not move or recreate a published tag. Prepare a new release candidate or
patch release for any correction that changes a binary, template,
configuration, or archive.
