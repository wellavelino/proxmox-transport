# proxmox-transport: agent instructions

- Work on a feature branch and open a pull request; never commit or push to `main`.
- The repo is public: never commit site details (IPs, hostnames, device lists, emails) or secrets. Site config and secrets live in each user's own private repo.
- Run `gofmt`, `go vet ./...`, `go build ./...`, `go mod tidy -diff`, and `CGO_ENABLED=1 go test -race -count=1 ./...` (plus `staticcheck ./...` and `govulncheck ./...` when installed) before pushing.
- Never run `proxmox-transport` against real hosts from an agent session unless the owner asks for that run.
