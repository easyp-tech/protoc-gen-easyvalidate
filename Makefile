PROTOVALIDATE_VERSION := v1.3.0
PROTOVALIDATE_DIR := .tmp/protovalidate
BIN_DIR := .tmp/bin
LINT_MODULES := . valir validateruntime compat benchmarks examples/basic_go testdata/compat/v0.1.0
VULN_MODULES := . valir validateruntime

.PHONY: build lint vuln test test-opaque conformance conformance-python conformance-typescript conformance-java conformance-kotlin conformance-wave1 conformance-swift conformance-dart conformance-rust conformance-wave2 conformance-csharp conformance-cpp conformance-wave3 conformance-all clean

build:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -o $(BIN_DIR)/protoc-gen-easyvalidate ./cmd/protoc-gen-easyvalidate

lint:
	@for mod in $(LINT_MODULES); do \
		echo "==> golangci-lint $$mod"; \
		(cd "$$mod" && golangci-lint run --config "$(CURDIR)/.golangci.yml" ./...) || exit 1; \
	done

vuln:
	@for mod in $(VULN_MODULES); do \
		echo "==> govulncheck $$mod"; \
		(cd "$$mod" && go run golang.org/x/vuln/cmd/govulncheck@latest -show verbose ./...) || exit 1; \
	done

test:
	(cd valir && go test -race -count=1 ./...)
	(cd validateruntime && go test -race -count=1 ./...)
	go test -race -count=1 ./...
	(cd testdata/compat/v0.1.0 && go test -race -count=1 ./...)
	(cd compat && go test -race -count=1 ./...)
	(cd examples/basic_go && go test -race -count=1 ./...)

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

conformance-python: $(BIN_DIR)/protovalidate-conformance
	go run ./tools/conformance/genconformance \
		-lang=python \
		-pv-dir $(PROTOVALIDATE_DIR) \
		-out-dir .tmp/conformance-python \
		-repo-root $(CURDIR)
	$(BIN_DIR)/protovalidate-conformance \
		--strict_error \
		--expected_failures=tools/conformance/expected_failures.yaml \
		--report_json=.tmp/conformance-report-python.json \
		$(CURDIR)/$(BIN_DIR)/conformance-executor-python

conformance-typescript: $(BIN_DIR)/protovalidate-conformance
	go run ./tools/conformance/genconformance \
		-lang=typescript \
		-pv-dir $(PROTOVALIDATE_DIR) \
		-out-dir .tmp/conformance-typescript \
		-repo-root $(CURDIR)
	$(BIN_DIR)/protovalidate-conformance \
		--strict_error \
		--expected_failures=tools/conformance/expected_failures.yaml \
		--report_json=.tmp/conformance-report-typescript.json \
		$(CURDIR)/$(BIN_DIR)/conformance-executor-typescript

conformance-java: $(BIN_DIR)/protovalidate-conformance
	go run ./tools/conformance/genconformance \
		-lang=java \
		-pv-dir $(PROTOVALIDATE_DIR) \
		-out-dir .tmp/conformance-java \
		-repo-root $(CURDIR)
	$(BIN_DIR)/protovalidate-conformance \
		--strict_error \
		--expected_failures=tools/conformance/expected_failures.yaml \
		--report_json=.tmp/conformance-report-java.json \
		$(CURDIR)/$(BIN_DIR)/conformance-executor-java

conformance-kotlin: $(BIN_DIR)/protovalidate-conformance
	go run ./tools/conformance/genconformance \
		-lang=kotlin \
		-pv-dir $(PROTOVALIDATE_DIR) \
		-out-dir .tmp/conformance-kotlin \
		-repo-root $(CURDIR)
	$(BIN_DIR)/protovalidate-conformance \
		--strict_error \
		--expected_failures=tools/conformance/expected_failures.yaml \
		--report_json=.tmp/conformance-report-kotlin.json \
		$(CURDIR)/$(BIN_DIR)/conformance-executor-kotlin

conformance-wave1: conformance-python conformance-typescript conformance-java conformance-kotlin

conformance-swift: $(BIN_DIR)/protovalidate-conformance
	go run ./tools/conformance/genconformance \
		-lang=swift \
		-pv-dir $(PROTOVALIDATE_DIR) \
		-out-dir .tmp/conformance-swift \
		-repo-root $(CURDIR)
	$(BIN_DIR)/protovalidate-conformance \
		--strict_error \
		--expected_failures=tools/conformance/expected_failures.yaml \
		--report_json=.tmp/conformance-report-swift.json \
		$(CURDIR)/$(BIN_DIR)/conformance-executor-swift

conformance-dart: $(BIN_DIR)/protovalidate-conformance
	go run ./tools/conformance/genconformance \
		-lang=dart \
		-pv-dir $(PROTOVALIDATE_DIR) \
		-out-dir .tmp/conformance-dart \
		-repo-root $(CURDIR)
	$(BIN_DIR)/protovalidate-conformance \
		--strict_error \
		--expected_failures=tools/conformance/expected_failures.yaml \
		--report_json=.tmp/conformance-report-dart.json \
		$(CURDIR)/$(BIN_DIR)/conformance-executor-dart

conformance-rust: $(BIN_DIR)/protovalidate-conformance
	go run ./tools/conformance/genconformance \
		-lang=rust \
		-pv-dir $(PROTOVALIDATE_DIR) \
		-out-dir .tmp/conformance-rust \
		-repo-root $(CURDIR)
	$(BIN_DIR)/protovalidate-conformance \
		--strict_error \
		--expected_failures=tools/conformance/expected_failures.yaml \
		--report_json=.tmp/conformance-report-rust.json \
		$(CURDIR)/$(BIN_DIR)/conformance-executor-rust

conformance-wave2: conformance-swift conformance-dart conformance-rust

conformance-csharp: $(BIN_DIR)/protovalidate-conformance
	go run ./tools/conformance/genconformance \
		-lang=csharp \
		-pv-dir $(PROTOVALIDATE_DIR) \
		-out-dir .tmp/conformance-csharp \
		-repo-root $(CURDIR)
	$(BIN_DIR)/protovalidate-conformance \
		--strict_error \
		--expected_failures=tools/conformance/expected_failures.yaml \
		--report_json=.tmp/conformance-report-csharp.json \
		$(CURDIR)/$(BIN_DIR)/conformance-executor-csharp

conformance-cpp: $(BIN_DIR)/protovalidate-conformance
	go run ./tools/conformance/genconformance \
		-lang=cpp \
		-pv-dir $(PROTOVALIDATE_DIR) \
		-out-dir .tmp/conformance-cpp \
		-repo-root $(CURDIR)
	$(BIN_DIR)/protovalidate-conformance \
		--strict_error \
		--expected_failures=tools/conformance/expected_failures.yaml \
		--report_json=.tmp/conformance-report-cpp.json \
		$(CURDIR)/$(BIN_DIR)/conformance-executor-cpp

conformance-wave3: conformance-csharp conformance-cpp

conformance-all: conformance conformance-wave1 conformance-wave2 conformance-wave3

clean:
	rm -rf .tmp
