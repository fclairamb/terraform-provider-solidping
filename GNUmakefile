# The SolidPing release whose API the provider is checked against (api/openapi.yaml, see
# api/coverage.yaml). Bumped by Renovate.
# renovate: datasource=github-releases depName=fclairamb/solidping
SOLIDPING_VERSION = v0.69.2
SPEC_URL = https://raw.githubusercontent.com/fclairamb/solidping/$(SOLIDPING_VERSION)/server/internal/app/openapi/openapi.yaml

default: build

build:
	go build ./...

install:
	go install .

fmt:
	gofmt -s -w .

lint:
	golangci-lint run ./...

# Unit tests only: the acceptance tests are skipped without TF_ACC.
test:
	go test ./... -count=1

# Acceptance tests, against the SolidPing server named by SOLIDPING_ENDPOINT / SOLIDPING_ORG
# (see README.md, "Developing").
testacc:
	TF_ACC=1 go test ./... -count=1 -timeout 30m -v

# Download the OpenAPI spec of SOLIDPING_VERSION into api/openapi.yaml. TestAPICoverage (part of
# `make test`) then lists what api/coverage.yaml does not classify yet.
api:
	curl -fsSL $(SPEC_URL) -o api/openapi.yaml

# API coverage only: every operation and request field of the spec, and the known gaps.
coverage:
	go test ./internal/provider -run TestAPICoverage -count=1 -v

# Regenerate docs/ from the schemas and examples/.
docs:
	go generate ./...

.PHONY: default build install fmt lint test testacc api coverage docs
