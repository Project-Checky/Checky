# Commands of the repository. `just` lists them.

host := "patsvm"

default:
    @just --list

# The command line as bin/checky. The dashboard of a checkout starts it from there.
# Without grpcnotrace the binary is a third larger: the debug pages of gRPC keep the linker from dropping unused methods.
build-cli:
    CGO_ENABLED=0 go build -trimpath -tags grpcnotrace -o bin/checky ./cmd/checky

# The linter runs through Go, in the version CI uses: one built with an older Go refuses this module.
# The checks CI runs, on this machine, without the race detector (CI has a job for it).
check: build-cli
    go vet ./...
    go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run ./...
    CHECKY_LLM_MODE=fake go test ./...
    cd sdk && go vet ./... && go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run ./... && go test ./...
    bin/checky catalog
    cd dashboard && pnpm lint && pnpm typecheck && pnpm test && pnpm build

# Build the image of the commit that is checked out, for the server (linux/amd64).
build:
    deploy/local-deploy.sh build

# Build the image, copy it to the server over SSH and start it there, with compose.yaml and nginx.conf.
deploy host=host:
    deploy/local-deploy.sh deploy {{host}}

# The checks, then the deploy.
ship host=host: check (deploy host)

# The last log lines of the containers on the server.
logs host=host:
    ssh {{host}} 'cd /opt/checky && sudo docker compose --env-file image.env logs --tail 50'
