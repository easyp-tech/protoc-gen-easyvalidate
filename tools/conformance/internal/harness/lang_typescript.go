package harness

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/typescript"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	tsLangName            = "typescript"
	tsValidateProtoRel    = "buf/validate/validate.proto"
	tsExecPerm            = 0o700
	tsToolsRelDir         = ".tmp/ts-tools"
	tsRuntimeRelativePath = "runtime/typescript"
)

//go:embed executor_runtime_typescript.ts.tmpl
var tsExecutorRuntimeCode string

type tsMsgEntry struct {
	FullName   string
	PbImport   string
	ValImport  string
	PbAlias    string
	ValAlias   string
	ShapeName  string
	SchemaName string
	ValFnName  string
}

type tsFileImport struct {
	Alias      string
	ImportPath string
}

// TypeScriptRunner builds the TypeScript protovalidate conformance executor.
type TypeScriptRunner struct{}

// NewTypeScriptRunner constructs a new TypeScript conformance runner.
func NewTypeScriptRunner() *TypeScriptRunner {
	return &TypeScriptRunner{}
}

// Language implements Runner.
func (*TypeScriptRunner) Language() string {
	return tsLangName
}

// Build compiles conformance protos with @bufbuild/protoc-gen-es and EasyValidate's
// TypeScript renderer, writes and compiles the strict TypeScript executor with tsc,
// and emits an executable wrapper script at .tmp/bin/conformance-executor-typescript.
func (*TypeScriptRunner) Build(ctx context.Context, cfg Config) (string, error) {
	protocGenES, tscBin, toolsDir, err := ensureTSTools(ctx, cfg.RepoRoot)
	if err != nil {
		return "", err
	}
	err = ensureTSRuntimeBuilt(ctx, cfg.RepoRoot, tscBin)
	if err != nil {
		return "", err
	}

	srcDir := filepath.Join(cfg.OutDir, "src")
	fds, compiled, err := generateTSConformanceSources(ctx, cfg, protocGenES, srcDir)
	if err != nil {
		return "", err
	}

	err = renderTSConformanceValidators(cfg, srcDir, fds, compiled)
	if err != nil {
		return "", err
	}

	entries, imports := collectTSMessageEntries(compiled.Files)
	err = writeTSConformanceProject(cfg, toolsDir, srcDir, entries, imports, compiled.CompileErrors)
	if err != nil {
		return "", err
	}
	err = RunCmd(ctx, tscBin, []string{"-p", filepath.Join(cfg.OutDir, "tsconfig.json")}, cfg.OutDir)
	if err != nil {
		return "", err
	}

	execBin, err := writeTSExecutorWrapper(cfg)
	if err != nil {
		return "", err
	}

	fmt.Fprintf(os.Stderr, "genconformance(typescript): registered %d messages (%d compile-time error messages), built %s\n",
		len(entries), len(compiled.CompileErrors), execBin)

	return execBin, nil
}

func generateTSConformanceSources(
	ctx context.Context,
	cfg Config,
	protocGenES, srcDir string,
) (*descriptorpb.FileDescriptorSet, *CompiledIR, error) {
	err := os.MkdirAll(srcDir, DirPerm)
	if err != nil {
		return nil, nil, fmt.Errorf("create ts conformance src dir %q: %w", srcDir, err)
	}

	protocInputs := appendTSUniqueProto(cfg.AllProtos, tsValidateProtoRel)
	fds, err := CompileDescriptors(ctx, DescriptorOptions{
		TestingRoot:  cfg.TestingRoot,
		ValProtoRoot: ValProtoRoot(cfg.RepoRoot),
		OutDir:       cfg.OutDir,
		WorkDir:      cfg.RepoRoot,
		AllProtos:    protocInputs,
		ExtraProtocArgs: []string{
			"--plugin=protoc-gen-es=" + protocGenES,
			"--es_out=" + srcDir,
			"--es_opt=target=ts,import_extension=.js",
		},
	})
	if err != nil {
		return nil, nil, err
	}

	compiled, err := ExtractAndCompileIR(cfg.CaseProtos, fds)
	if err != nil {
		return nil, nil, err
	}

	return fds, compiled, nil
}

func appendTSUniqueProto(paths []string, extra string) []string {
	if slices.Contains(paths, extra) {
		return paths
	}
	out := make([]string, 0, len(paths)+1)
	out = append(out, paths...)
	out = append(out, extra)

	return out
}

func ensureTSTools(ctx context.Context, repoRoot string) (string, string, string, error) {
	toolsDir := filepath.Join(repoRoot, tsToolsRelDir)
	protocGenES := filepath.Join(toolsDir, "node_modules", ".bin", "protoc-gen-es")
	tscBin := filepath.Join(toolsDir, "node_modules", ".bin", "tsc")
	if fileExists(protocGenES) && fileExists(tscBin) {
		return protocGenES, tscBin, toolsDir, nil
	}

	err := os.MkdirAll(toolsDir, DirPerm)
	if err != nil {
		return "", "", "", fmt.Errorf("create ts-tools dir %q: %w", toolsDir, err)
	}
	pkgJSON := filepath.Join(toolsDir, "package.json")
	if !fileExists(pkgJSON) {
		initContent := "{\n  \"private\": true,\n  \"type\": \"module\"\n}\n"
		err = os.WriteFile(pkgJSON, []byte(initContent), FilePerm)
		if err != nil {
			return "", "", "", fmt.Errorf("write ts-tools package.json: %w", err)
		}
	}
	args := []string{
		"install", "--no-audit", "--no-fund",
		"@bufbuild/protobuf@^2.2.0",
		"@bufbuild/protoc-gen-es@^2.2.0",
		"typescript@^5.7.0",
		"@types/node@^22.0.0",
	}
	err = RunCmd(ctx, "npm", args, toolsDir)
	if err != nil {
		return "", "", "", err
	}

	return protocGenES, tscBin, toolsDir, nil
}

func ensureTSRuntimeBuilt(ctx context.Context, repoRoot, tscBin string) error {
	rtDir := filepath.Join(repoRoot, tsRuntimeRelativePath)
	rtIndex := filepath.Join(rtDir, "dist", "index.js")
	if fileExists(rtIndex) {
		return nil
	}

	return RunCmd(ctx, tscBin, []string{"-p", filepath.Join(rtDir, "tsconfig.json")}, rtDir)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}

func renderTSConformanceValidators(
	cfg Config,
	srcDir string,
	fds *descriptorpb.FileDescriptorSet,
	compiled *CompiledIR,
) error {
	params := []string{"lang=typescript", "runtime=package", "ts_import_ext=.js"}
	plugin, parsedOpts, err := NewProtogenPlugin(cfg.CaseProtos, fds, params)
	if err != nil {
		return err
	}

	err = typescript.NewRenderer().Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     parsedOpts,
		FilesByPath: compiled.FilesByPath,
	}, compiled.Files)
	if err != nil {
		return fmt.Errorf("render typescript conformance validators: %w", err)
	}

	return WriteGeneratedFiles(srcDir, plugin.Response())
}

func collectTSMessageEntries(irFiles []*valir.File) ([]tsMsgEntry, []tsFileImport) {
	var entries []tsMsgEntry
	importAlias := make(map[string]string)
	var imports []tsFileImport

	internImport := func(impPath, prefix string) string {
		if alias, ok := importAlias[impPath]; ok {
			return alias
		}
		alias := fmt.Sprintf("%s%d", prefix, len(imports)+1)
		importAlias[impPath] = alias
		imports = append(imports, tsFileImport{Alias: alias, ImportPath: impPath})

		return alias
	}

	for _, fileIR := range irFiles {
		if fileIR.Descriptor == nil {
			continue
		}
		shapes := typescript.FileShapeNames(fileIR.Descriptor)
		base := strings.TrimSuffix(fileIR.Path, ".proto")
		pbImp := "./" + base + "_pb.js"
		valImp := "./" + base + "_validate.js"

		var walk func(msgs []*valir.Message)
		walk = func(msgs []*valir.Message) {
			for _, msg := range msgs {
				shape := shapes[msg.FullName]
				pbAlias := internImport(pbImp, "pb")
				valAlias := internImport(valImp, "val")
				entries = append(entries, tsMsgEntry{
					FullName:   msg.FullName,
					PbImport:   pbImp,
					ValImport:  valImp,
					PbAlias:    pbAlias,
					ValAlias:   valAlias,
					ShapeName:  shape,
					SchemaName: shape + "Schema",
					ValFnName:  "validateAll" + shape,
				})
				walk(msg.Nested)
			}
		}
		walk(fileIR.Messages)
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].FullName < entries[j].FullName })

	return entries, imports
}

func writeTSConformanceProject(
	cfg Config,
	toolsDir, srcDir string,
	entries []tsMsgEntry,
	imports []tsFileImport,
	compileErrors map[string]string,
) error {
	err := linkTSNodeModules(cfg.OutDir, cfg.RepoRoot, toolsDir)
	if err != nil {
		return err
	}

	pkgJSON := "{\n  \"name\": \"easyvalidate-conformance-ts\",\n  \"private\": true,\n  \"type\": \"module\"\n}\n"
	err = os.WriteFile(filepath.Join(cfg.OutDir, "package.json"), []byte(pkgJSON), FilePerm)
	if err != nil {
		return fmt.Errorf("write ts conformance package.json: %w", err)
	}

	tsconfig := `{
  "compilerOptions": {
    "target": "ES2022",
    "module": "NodeNext",
    "moduleResolution": "NodeNext",
    "strict": true,
    "esModuleInterop": true,
    "skipLibCheck": true,
    "outDir": "./dist",
    "rootDir": "./src"
  },
  "include": ["src/**/*.ts"]
}
`
	err = os.WriteFile(filepath.Join(cfg.OutDir, "tsconfig.json"), []byte(tsconfig), FilePerm)
	if err != nil {
		return fmt.Errorf("write ts conformance tsconfig.json: %w", err)
	}

	return writeTSExecutorSource(srcDir, entries, imports, compileErrors)
}

func linkTSNodeModules(outDir, repoRoot, toolsDir string) error {
	nmDir := filepath.Join(outDir, "node_modules")
	easypScope := filepath.Join(nmDir, "@easyp-tech")
	err := os.MkdirAll(easypScope, DirPerm)
	if err != nil {
		return fmt.Errorf("create node_modules scope %q: %w", easypScope, err)
	}

	links := [][2]string{
		{
			filepath.Join(toolsDir, "node_modules", "@bufbuild"),
			filepath.Join(nmDir, "@bufbuild"),
		},
		{
			filepath.Join(toolsDir, "node_modules", "@types"),
			filepath.Join(nmDir, "@types"),
		},
		{
			filepath.Join(repoRoot, tsRuntimeRelativePath),
			filepath.Join(easypScope, "validate-runtime"),
		},
	}
	for _, pair := range links {
		_ = os.RemoveAll(pair[1])
		err = os.Symlink(pair[0], pair[1])
		if err != nil {
			return fmt.Errorf("symlink %q -> %q: %w", pair[1], pair[0], err)
		}
	}

	return nil
}

const tsExecutorHeader = `// Code generated by genconformance. DO NOT EDIT.

import * as fs from "node:fs";
import { create, fromBinary, toBinary } from "@bufbuild/protobuf";
import type { DescMessage } from "@bufbuild/protobuf";
import type {
  DescriptorProto,
  FieldDescriptorProto,
  FieldDescriptorProto_Type,
  FileDescriptorSet,
} from "@bufbuild/protobuf/wkt";
import { ValidationError, ValidationRuntimeError } from "@easyp-tech/validate-runtime";
import type { FieldPathElement as EvFieldPathElement } from "@easyp-tech/validate-runtime";
import {
  TestConformanceRequestSchema,
  TestConformanceResponseSchema,
  TestResultSchema,
} from "./buf/validate/conformance/harness/harness_pb.js";
import type { TestResult } from "./buf/validate/conformance/harness/harness_pb.js";
import {
  FieldPathElementSchema,
  FieldPathSchema,
  FieldRulesSchema,
  ViolationSchema,
  ViolationsSchema,
} from "./buf/validate/validate_pb.js";
import type {
  FieldPath,
  FieldPathElement,
  Violation as ProtoViolation,
} from "./buf/validate/validate_pb.js";

`

func writeTSExecutorSource(
	srcDir string,
	entries []tsMsgEntry,
	imports []tsFileImport,
	compileErrors map[string]string,
) error {
	errKeys := make([]string, 0, len(compileErrors))
	for key := range compileErrors {
		errKeys = append(errKeys, key)
	}
	sort.Strings(errKeys)

	var buf bytes.Buffer
	buf.WriteString(tsExecutorHeader)
	for _, imp := range imports {
		fmt.Fprintf(&buf, "import * as %s from %s;\n", imp.Alias, strconv.Quote(imp.ImportPath))
	}
	buf.WriteString("\ninterface CaseEntry {\n  schema: DescMessage;\n  validate: (msg: unknown) => void;\n}\n\n")

	buf.WriteString("const CASE_REGISTRY: Record<string, CaseEntry> = {\n")
	for _, ent := range entries {
		fmt.Fprintf(&buf, "  %s: { schema: %s.%s, validate: (m) => %s.%s(m as %s.%s) },\n",
			strconv.Quote(ent.FullName),
			ent.PbAlias, ent.SchemaName,
			ent.ValAlias, ent.ValFnName,
			ent.PbAlias, ent.ShapeName,
		)
	}
	buf.WriteString("};\n\n")

	buf.WriteString("const COMPILE_ERRORS: Record<string, string> = {\n")
	for _, key := range errKeys {
		fmt.Fprintf(&buf, "  %s: %s,\n", strconv.Quote(key), strconv.Quote(compileErrors[key]))
	}
	buf.WriteString("};\n\n")
	buf.WriteString(tsExecutorRuntimeCode)

	execPath := filepath.Join(srcDir, "executor.ts")
	err := os.WriteFile(execPath, buf.Bytes(), FilePerm)
	if err != nil {
		return fmt.Errorf("write ts executor %q: %w", execPath, err)
	}

	return nil
}

func writeTSExecutorWrapper(cfg Config) (string, error) {
	execBin := ExecutorBinPath(cfg.RepoRoot, tsLangName)
	err := os.MkdirAll(filepath.Dir(execBin), DirPerm)
	if err != nil {
		return "", fmt.Errorf("create executor bin dir %q: %w", filepath.Dir(execBin), err)
	}
	entryJS := filepath.Join(cfg.OutDir, "dist", "executor.js")
	script := fmt.Sprintf("#!/usr/bin/env bash\nset -euo pipefail\nexec node %s \"$@\"\n", strconv.Quote(entryJS))
	err = os.WriteFile(execBin, []byte(script), FilePerm)
	if err != nil {
		return "", fmt.Errorf("write ts executor wrapper %q: %w", execBin, err)
	}
	//nolint:gosec // Conformance executor wrapper must be executable by the owner.
	err = os.Chmod(execBin, tsExecPerm)
	if err != nil {
		return "", fmt.Errorf("chmod ts executor wrapper %q: %w", execBin, err)
	}

	return execBin, nil
}
