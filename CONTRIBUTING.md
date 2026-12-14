# Contributing

- **Build and test:** Run the checks from [CI](.github/workflows/ci.yml) before opening a pull request:
  ```sh
  test -z "$(gofmt -l .)"
  go vet ./...
  go build ./...
  go mod tidy -diff
  CGO_ENABLED=1 go test -race -count=1 ./...
  staticcheck ./...
  govulncheck ./...
  ```
  Unit tests use fakes only; none talk to a real Proxmox host.
- **Pull requests only,** small and about one thing. Nothing is pushed to `main` directly.
- **Never commit site config or secrets:** no real hostnames, IP addresses, emails, or API tokens in code, tests, docs, or commit messages. Use `.example` names (`pve1.example`) and synthetic values.

Security issues go through [SECURITY.md](SECURITY.md), not public issues.
