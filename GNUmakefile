GO ?=		go
GOLINTCMD ?=	golangci-lint
MKDIR ?=	mkdir -p

VERSION=	$(shell cat VERSION)
LDFLAGS=	-ldflags "-X 'main.version=$(VERSION)'"
GOVULNCHECK=	golang.org/x/vuln/cmd/govulncheck@v1.11.0

CGO_ENABLED ?=	0
TEST_FLAGS ?=	-race -cover -coverprofile=coverage.out

.PHONY: all
all: build

.PHONY: build
build:
	@$(MKDIR) bin
	CGO_ENABLED=$(CGO_ENABLED) $(GO) build $(LDFLAGS) -o bin/mcpgen .

.PHONY: test
test:
	CGO_ENABLED=1 $(GO) test $(TEST_FLAGS) ./...

.PHONY: lint
lint: vet
	$(GOLINTCMD) run ./...

.PHONY: vet
vet:
	$(GO) vet ./...

.PHONY: fmt
fmt:
	gofmt -w main.go main_test.go internal mcp
	$(GO) fix -omitzero=false ./...
	$(GOLINTCMD) run --fix ./...

.PHONY: vulncheck
vulncheck:
	$(GO) run $(GOVULNCHECK) ./...

# The demo is a separate module that uses this checkout of mcpgen.
.PHONY: demo
demo: build
	cd examples/demo && ../../bin/mcpgen generate && $(GO) build -o demo-server .

.PHONY: clean
clean:
	$(RM) -r bin dist coverage.out examples/demo/demo-server
