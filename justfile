# Tasks spanning the builder and handler Go modules. Each recipe runs the
# module's own go/golangci-lint command in both modules.

modules := "builder handler"
bin := justfile_directory() / ".local/bin"
# kama has no release tag, so the generator is pinned by commit.
kama := "github.com/ngicks/kama/kamalib/cmd/kama-simple@v0.0.0-20261216231012-0b8bdfbb5f3c"

default: check

# Format, lint, vet, build and test both modules.
check: fmt lint vet build test

# Build both CLIs into .local/bin.
build:
    mkdir -p "{{ bin }}"
    cd builder && go build ./... && CGO_ENABLED=0 go build -o "{{ bin }}/building-site" ./cmd/building-site
    cd handler && go build ./... && CGO_ENABLED=0 go build -o "{{ bin }}/building-site-handler" ./cmd/building-site-handler

# Regenerate the committed generated files of the builder module: the config.json
# tagged unions, and resource.tar from resource/.
generate:
    cd builder && go run "{{ kama }}"
    cd builder && go run ./internal/cmd/resourcetar resource.tar resource

test:
    for m in {{ modules }}; do (cd "$m" && go test -count=1 ./...) || exit 1; done

lint:
    for m in {{ modules }}; do (cd "$m" && golangci-lint run ./...) || exit 1; done

vet:
    for m in {{ modules }}; do (cd "$m" && go vet -vettool="$(command -v ngcheckers)" ./...) || exit 1; done

fmt:
    for m in {{ modules }}; do (cd "$m" && find . -name '*.go' -print0 | xargs -0 golangci-lint fmt) || exit 1; done

tidy:
    for m in {{ modules }}; do (cd "$m" && go mod tidy) || exit 1; done
