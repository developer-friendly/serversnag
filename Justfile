set export

CGO_ENABLED := "0"
pkgs := "./ ./cmd/... ./internal/..."

default:
    @just --list

# Install Go and web dependencies.
deps:
    go mod download
    if [ -f package.json ]; then bun install; fi

# Run Go tests with the race detector (needs cgo).
test:
    CGO_ENABLED=1 go test -race {{pkgs}}

lint:
    golangci-lint run {{pkgs}}

check: lint test

build:
    go build -trimpath -o serversnag .

sec-vuln:
    govulncheck {{pkgs}}

sec-secrets:
    gitleaks git --no-banner --redact

sec-all: sec-vuln sec-secrets

# Compile the MJML email templates (needs `bun install`).
build-mail-templates:
    cd internal/mailer && go generate ./...

# Fail when compiled email templates are out of date with their MJML sources.
check-mail-templates: build-mail-templates
    git diff --exit-code -- internal/mailer/templates/compiled

# Refresh the pre-rendered type list from production. Before launch, read
# Hetzner directly: HCLOUD_TOKEN=… go run . export-server-types > shared/server-types.json
sync-server-types api="https://api.serversnag.com":
    go run . export-server-types --from-api {{api}} > shared/server-types.json
