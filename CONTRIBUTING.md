# Contributing

Contributions are welcome. Work from an issue or a narrowly scoped branch, and
keep compatibility claims tied to reproducible evidence.

```sh
make fmt
make vet
make test
make build
```

Pull requests that affect discovery or item keys must explain identity and
template compatibility. Include duplicate-name tests where relevant, document
permission or security effects, and update `CHANGELOG.md`. Do not silently
change LLD macros or item-key parameters.

Use focused commits where practical. Never commit production host
configurations, customer-identifying socket paths, secrets, credentials,
signing material, or unredacted logs.

This project is licensed under Apache-2.0. Code or templates imported from any
external project require provenance and license review before inclusion. In
particular, do not copy GPL-licensed implementation code into this repository.
