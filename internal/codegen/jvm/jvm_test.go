package jvm_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/pipeline"
)

func compileProtoToFDS(t *testing.T, protoFile string) *descriptorpb.FileDescriptorSet {
	t.Helper()

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	outPath := filepath.Join(t.TempDir(), "fds.binpb")
	cmd := exec.CommandContext(
		context.Background(),
		"protoc",
		"-I", filepath.Join(repoRoot, "examples", "basic_go", "proto"),
		"-I", filepath.Join(repoRoot, "proto"),
		"--include_imports",
		"--descriptor_set_out="+outPath,
		protoFile,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("protoc failed: %v\n%s", err, out)
	}

	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read fds: %v", err)
	}
	var fds descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(raw, &fds); err != nil {
		t.Fatalf("unmarshal fds: %v", err)
	}

	return &fds
}

func runPipeline(t *testing.T, fds *descriptorpb.FileDescriptorSet, target, param string) *pluginpb.CodeGeneratorResponse {
	t.Helper()

	cloned := proto.CloneOf(fds)
	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{target},
		ProtoFile:      cloned.GetFile(),
		Parameter:      new(param),
	}
	resp := pipeline.Run(req)
	if resp.GetError() != "" {
		t.Fatalf("pipeline.Run(%q) failed: %s", param, resp.GetError())
	}

	return resp
}

func findGeneratedFile(resp *pluginpb.CodeGeneratorResponse, suffix string) *pluginpb.CodeGeneratorResponse_File {
	for _, file := range resp.GetFile() {
		if strings.HasSuffix(file.GetName(), suffix) {
			return file
		}
	}

	return nil
}

func TestJavaSingleOuterAndPackageMode(t *testing.T) {
	t.Parallel()

	fds := compileProtoToFDS(t, "orders/v1/orders.proto")
	resp := runPipeline(t, fds, "orders/v1/orders.proto", "lang=java,runtime=package")

	if len(resp.GetFile()) != 1 {
		t.Fatalf("expected 1 generated file, got %d", len(resp.GetFile()))
	}
	gen := resp.GetFile()[0]
	if gen.GetName() != "orders/v1/OrdersValidators.java" {
		t.Fatalf("unexpected file name: %q", gen.GetName())
	}
	src := gen.GetContent()
	for _, want := range []string{
		"package orders.v1;",
		"public final class OrdersValidators",
		"GencodeVersion.checkVersion(tech.easyp.validate.runtime.GencodeVersion.GENCODE_VERSION)",
		`public static final String CODE_ORD_ID_INVALID = "ORD_ID_INVALID";`,
		`public static final String CODE_ORD_CUSTOMER_EMAIL_INVALID = "ORD_CUSTOMER_EMAIL_INVALID";`,
		"public static void validate(orders.v1.Orders.CreateOrderRequest msg)",
		"public static void validateAll(orders.v1.Orders.CreateOrderRequest msg)",
		"public static void validate(orders.v1.Orders.CreateOrderRequest msg, tech.easyp.validate.runtime.ValidateOptions opts)",
		"FormatValidators.isUuid(",
		"FormatValidators.isEmail(",
		"st.pushSkips(",
		"st.setActiveFieldMask(",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("generated Java source missing %q", want)
		}
	}
}

func TestJavaMultipleFilesAndOptionsAndInlineRuntime(t *testing.T) {
	t.Parallel()

	fds := compileProtoToFDS(t, "orders/v1/orders.proto")
	for _, fdp := range fds.GetFile() {
		if fdp.GetName() == "orders/v1/orders.proto" {
			if fdp.GetOptions() == nil {
				fdp.Options = &descriptorpb.FileOptions{}
			}
			fdp.Options.JavaPackage = new("com.acme.orders.v1")
			fdp.Options.JavaMultipleFiles = new(true)
			fdp.Options.JavaOuterClassname = new("OrdersProto")
		}
	}

	resp := runPipeline(t, fds, "orders/v1/orders.proto", "lang=java,runtime=inline")

	createFile := findGeneratedFile(resp, "com/acme/orders/v1/CreateOrderRequestValidator.java")
	if createFile == nil {
		t.Fatal("missing CreateOrderRequestValidator.java")
	}
	shipFile := findGeneratedFile(resp, "com/acme/orders/v1/ShippingAddressValidator.java")
	if shipFile == nil {
		t.Fatal("missing ShippingAddressValidator.java")
	}
	if !strings.Contains(createFile.GetContent(), "package com.acme.orders.v1;") {
		t.Error("expected java_package com.acme.orders.v1")
	}
	if !strings.Contains(createFile.GetContent(), "com.acme.orders.v1.CreateOrderRequest msg") {
		t.Error("expected top-level message FQN without outer class when java_multiple_files=true")
	}
	if !strings.Contains(createFile.GetContent(), "com.acme.orders.v1.ShippingAddressValidator.validateWithState(") {
		t.Error("expected static sub-message validator call to ShippingAddressValidator")
	}
	if findGeneratedFile(resp, "tech/easyp/validate/runtime/FormatValidators.java") == nil {
		t.Error("runtime=inline must emit embedded Java runtime files")
	}
}

func TestKotlinExtensionsAndInlineRuntime(t *testing.T) {
	t.Parallel()

	fds := compileProtoToFDS(t, "orders/v1/orders.proto")
	resp := runPipeline(t, fds, "orders/v1/orders.proto", "lang=kt,runtime=inline")

	ktFile := findGeneratedFile(resp, "orders/v1/OrdersValidateKt.kt")
	if ktFile == nil {
		t.Fatal("missing OrdersValidateKt.kt")
	}
	src := ktFile.GetContent()
	for _, want := range []string{
		`@file:JvmName("OrdersValidateKt")`,
		"package orders.v1",
		`public const val CODE_ORD_ID_INVALID: String = "ORD_ID_INVALID"`,
		"public fun orders.v1.Orders.CreateOrderRequest.validate()",
		"public fun orders.v1.Orders.CreateOrderRequest.validateAll()",
		"public fun orders.v1.Orders.CreateOrderRequest.validate(block: tech.easyp.validate.runtime.kotlin.ValidateOptionsBuilder.() -> Unit)",
		"public object OrdersValidateSupport",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("generated Kotlin source missing %q", want)
		}
	}
	if findGeneratedFile(resp, "tech/easyp/validate/runtime/kotlin/ValidateOptionsDsl.kt") == nil {
		t.Error("Kotlin runtime=inline must emit ValidateOptionsDsl.kt")
	}
	if findGeneratedFile(resp, "tech/easyp/validate/runtime/FormatValidators.java") == nil {
		t.Error("Kotlin runtime=inline must emit embedded Java core runtime files")
	}
}
