PROTOVALIDATE_VERSION := v1.3.0
PROTOVALIDATE_DIR := .tmp/protovalidate
BIN_DIR := .tmp/bin

.PHONY: build test test-opaque conformance clean

build:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -o $(BIN_DIR)/protoc-gen-easyvalidate ./cmd/protoc-gen-easyvalidate

test:
	(cd valir && go test -race -count=1 ./...)
	(cd validateruntime && go test -race -count=1 ./...)
	go test -race -count=1 ./...

test-opaque:
	(cd validateruntime && go test -race -tags=protoopaque -count=1 ./...)
	go test -race -tags=protoopaque -count=1 ./internal/testproto/...
	(cd compat && go test -race -tags=protoopaque -count=1 ./...)

$(PROTOVALIDATE_DIR):
	@mkdir -p .tmp
	git clone --depth 1 --branch $(PROTOVALIDATE_VERSION) https://github.com/bufbuild/protovalidate.git $(PROTOVALIDATE_DIR)

$(BIN_DIR)/protovalidate-conformance: $(PROTOVALIDATE_DIR)
	@mkdir -p $(BIN_DIR)
	(cd $(PROTOVALIDATE_DIR)/tools && go build -o $(CURDIR)/$(BIN_DIR)/protovalidate-conformance ./protovalidate-conformance)

$(BIN_DIR)/protoc-gen-go:
	@mkdir -p $(BIN_DIR)
	GOBIN=$(CURDIR)/$(BIN_DIR) go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12

conformance: $(BIN_DIR)/protovalidate-conformance $(BIN_DIR)/protoc-gen-go
	go run ./tools/conformance/genconformance \
		-pv-dir $(PROTOVALIDATE_DIR) \
		-out-dir .tmp/conformance-gen \
		-protoc-gen-go $(BIN_DIR)/protoc-gen-go \
		-repo-root $(CURDIR)
	$(BIN_DIR)/protovalidate-conformance \
		--strict_error \
		--expected_failures=tools/conformance/expected_failures.yaml \
		--report_json=.tmp/conformance-report.json \
		$(CURDIR)/$(BIN_DIR)/conformance-executor

clean:
	rm -rf .tmp
