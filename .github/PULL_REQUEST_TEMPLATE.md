## Summary

Describe the change and why it is needed.

## Scope

- [ ] Product code
- [ ] Tests
- [ ] Documentation
- [ ] Evaluation cases or tooling
- [ ] Helm or deployment

## Safety

- [ ] Kubernetes access remains read-only unless this is the opt-in scenario CLI.
- [ ] No credentials, Secret data, kubeconfigs, provider keys or private evidence are included.
- [ ] New cluster permissions or data-sharing behavior are documented.
- [ ] Historical scenario semantics and committed artifacts remain reproducible.

## Verification

List the commands and environments used.

```sh
go test -race ./...
go vet ./...
go build ./...
python3 evaluation/validate.py
python3 -m unittest evaluation/test_case_matrix.py
```

## Notes

Call out migrations, compatibility changes or follow-up work.
