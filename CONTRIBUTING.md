# Contributing

See [local development](docs/development.md) for setup and [testing](docs/testing.md) for checks. Use a disposable cluster for integration tests. Run `make test` for the Go suite and `make test-evaluation` for the public evaluation cases.

Keep changes focused. Update the API contract and documentation when behavior changes. Add tests for authorization, data handling, and Kubernetes behavior affected by a change. Do not commit credentials, retained cluster evidence, reviewer packets or other private evaluation artifacts.

Kubernetes operations must remain read-only. Investigation tools require validated inputs, authorization, bounded results, and evidence references. Provider credentials and Secret contents must not appear in API responses or model context.

Review dependency licenses and preserve required notices in
[THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt) when adding or updating dependencies. Contributions use Apache-2.0. Report security issues privately to the maintainers without including credentials or unredacted cluster logs.
