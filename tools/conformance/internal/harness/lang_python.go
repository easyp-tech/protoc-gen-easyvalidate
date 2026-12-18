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
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/python"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	pyLangName            = "python"
	pyValidateProtoRel    = "buf/validate/validate.proto"
	pyExecPerm            = 0o700
	pyRuntimeRelativePath = "runtime/python"
)

//go:embed executor_runtime_python.py.tmpl
var pyExecutorRuntimeCode string

type pyMsgEntry struct {
	FullName    string
	Pb2Module   string
	QualClass   string
	ValModule   string
	ProtoSource string
}

// PythonRunner builds the Python protovalidate conformance executor wrapper.
type PythonRunner struct{}

// NewPythonRunner constructs a new Python conformance runner.
func NewPythonRunner() *PythonRunner {
	return &PythonRunner{}
}

// Language implements Runner.
func (*PythonRunner) Language() string {
	return pyLangName
}

// Build compiles conformance protos with protoc --python_out and EasyValidate's
// Python renderer, writes the Python conformance executor script, and emits an
// executable wrapper script at .tmp/bin/conformance-executor-python.
func (*PythonRunner) Build(ctx context.Context, cfg Config) (string, error) {
	protocInputs := appendUniqueProto(cfg.AllProtos, pyValidateProtoRel)
	fds, err := CompileDescriptors(ctx, DescriptorOptions{
		TestingRoot:  cfg.TestingRoot,
		ValProtoRoot: ValProtoRoot(cfg.RepoRoot),
		OutDir:       cfg.OutDir,
		WorkDir:      cfg.RepoRoot,
		AllProtos:    protocInputs,
		ExtraProtocArgs: []string{
			"--python_out=" + cfg.OutDir,
		},
	})
	if err != nil {
		return "", err
	}

	compiled, err := ExtractAndCompileIR(cfg.CaseProtos, fds)
	if err != nil {
		return "", err
	}

	err = renderPythonConformanceValidators(cfg, fds, compiled)
	if err != nil {
		return "", err
	}

	entries := collectPythonMessageEntries(compiled.Files)
	err = writePythonExecutorScript(cfg.OutDir, entries, compiled.CompileErrors)
	if err != nil {
		return "", err
	}

	execBin, err := writePythonExecutorWrapper(cfg)
	if err != nil {
		return "", err
	}

	fmt.Fprintf(os.Stderr, "genconformance(python): registered %d messages (%d compile-time error messages), built %s\n",
		len(entries), len(compiled.CompileErrors), execBin)

	return execBin, nil
}

func appendUniqueProto(paths []string, extra string) []string {
	if slices.Contains(paths, extra) {
		return paths
	}
	out := make([]string, 0, len(paths)+1)
	out = append(out, paths...)
	out = append(out, extra)

	return out
}

func renderPythonConformanceValidators(
	cfg Config,
	fds *descriptorpb.FileDescriptorSet,
	compiled *CompiledIR,
) error {
	plugin, parsedOpts, err := NewProtogenPlugin(cfg.CaseProtos, fds, []string{"lang=python"})
	if err != nil {
		return err
	}

	err = python.NewRenderer().Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     parsedOpts,
		FilesByPath: compiled.FilesByPath,
	}, compiled.Files)
	if err != nil {
		return fmt.Errorf("render python conformance validators: %w", err)
	}

	return WriteGeneratedFiles(cfg.OutDir, plugin.Response())
}

func collectPythonMessageEntries(irFiles []*valir.File) []pyMsgEntry {
	var entries []pyMsgEntry
	var walk func(filePath string, msg *valir.Message)
	walk = func(filePath string, msg *valir.Message) {
		baseMod := protoPathToPyModuleBase(filePath)
		entries = append(entries, pyMsgEntry{
			FullName:    msg.FullName,
			Pb2Module:   baseMod + "_pb2",
			QualClass:   pyQualClassName(msg),
			ValModule:   baseMod + "_validate",
			ProtoSource: filePath,
		})
		for _, nested := range msg.Nested {
			walk(filePath, nested)
		}
	}
	for _, irFile := range irFiles {
		for _, msg := range irFile.Messages {
			walk(irFile.Path, msg)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].FullName < entries[j].FullName })

	return entries
}

func protoPathToPyModuleBase(protoPath string) string {
	trimmed := strings.TrimSuffix(protoPath, ".proto")
	trimmed = strings.ReplaceAll(trimmed, "-", "_")

	return strings.ReplaceAll(trimmed, "/", ".")
}

func pyQualClassName(msg *valir.Message) string {
	parts := []string{msg.ProtoName}
	for parent := msg.Parent; parent != nil; parent = parent.Parent {
		parts = append(parts, parent.ProtoName)
	}
	for left, right := 0, len(parts)-1; left < right; left, right = left+1, right-1 {
		parts[left], parts[right] = parts[right], parts[left]
	}

	return strings.Join(parts, ".")
}

func writePythonExecutorScript(
	outDir string,
	entries []pyMsgEntry,
	compileErrors map[string]string,
) error {
	var buf bytes.Buffer
	writePythonExecutorHeader(&buf, entries)
	writePythonExecutorLookup(&buf, compileErrors)
	buf.WriteString(pyExecutorRuntimeCode)

	execPath := filepath.Join(outDir, "executor.py")
	err := os.WriteFile(execPath, buf.Bytes(), FilePerm)
	if err != nil {
		return fmt.Errorf("write python executor %q: %w", execPath, err)
	}

	return nil
}

func writePythonExecutorHeader(buf *bytes.Buffer, entries []pyMsgEntry) {
	buf.WriteString("# Code generated by genconformance. DO NOT EDIT.\n")
	buf.WriteString("from __future__ import annotations\n\n")
	buf.WriteString("import importlib\nimport sys\nfrom typing import Any\n\n")
	buf.WriteString("from buf.validate import validate_pb2\n")
	buf.WriteString("from buf.validate.conformance.harness import harness_pb2\n")
	buf.WriteString("from easyp_validate_runtime import SubscriptKind, ValidationError, ValidationRuntimeError\n\n")

	buf.WriteString("MSG_SPECS: dict[str, tuple[str, str, str]] = {\n")
	for _, ent := range entries {
		fmt.Fprintf(buf, "    %s: (%s, %s, %s),\n",
			strconv.Quote(ent.FullName),
			strconv.Quote(ent.Pb2Module),
			strconv.Quote(ent.QualClass),
			strconv.Quote(ent.ValModule),
		)
	}
	buf.WriteString("}\n\n")
}

func writePythonExecutorLookup(buf *bytes.Buffer, compileErrors map[string]string) {
	errKeys := make([]string, 0, len(compileErrors))
	for key := range compileErrors {
		errKeys = append(errKeys, key)
	}
	sort.Strings(errKeys)

	buf.WriteString("_MOD_CACHE: dict[str, Any] = {}\n")
	buf.WriteString("_ENTRY_CACHE: dict[str, tuple[Any, Any]] = {}\n\n")
	buf.WriteString("def _import_cached(mod_name: str) -> Any:\n")
	buf.WriteString("    mod = _MOD_CACHE.get(mod_name)\n")
	buf.WriteString("    if mod is None:\n")
	buf.WriteString("        mod = importlib.import_module(mod_name)\n")
	buf.WriteString("        _MOD_CACHE[mod_name] = mod\n")
	buf.WriteString("    return mod\n\n")

	buf.WriteString("def _get_msg_entry(full_name: str) -> tuple[Any, Any] | None:\n")
	buf.WriteString("    cached = _ENTRY_CACHE.get(full_name)\n")
	buf.WriteString("    if cached is not None:\n")
	buf.WriteString("        return cached\n")
	buf.WriteString("    spec = MSG_SPECS.get(full_name)\n")
	buf.WriteString("    if spec is None:\n")
	buf.WriteString("        return None\n")
	buf.WriteString("    pb2_mod = _import_cached(spec[0])\n")
	buf.WriteString("    cls: Any = pb2_mod\n")
	buf.WriteString("    for part in spec[1].split('.'):\n")
	buf.WriteString("        cls = getattr(cls, part)\n")
	buf.WriteString("    val_mod = _import_cached(spec[2])\n")
	buf.WriteString("    entry = (cls, val_mod)\n")
	buf.WriteString("    _ENTRY_CACHE[full_name] = entry\n")
	buf.WriteString("    return entry\n\n")

	buf.WriteString("COMPILE_ERRORS: dict[str, str] = {\n")
	for _, key := range errKeys {
		fmt.Fprintf(buf, "    %s: %s,\n", strconv.Quote(key), strconv.Quote(compileErrors[key]))
	}
	buf.WriteString("}\n\n")
}

func writePythonExecutorWrapper(cfg Config) (string, error) {
	execBin := ExecutorBinPath(cfg.RepoRoot, pyLangName)
	err := os.MkdirAll(filepath.Dir(execBin), DirPerm)
	if err != nil {
		return "", fmt.Errorf("create executor bin dir: %w", err)
	}

	venvPython := filepath.Join(cfg.RepoRoot, ".tmp", "py-venv", "bin", "python")
	runtimeDir := filepath.Join(cfg.RepoRoot, pyRuntimeRelativePath)
	execScript := filepath.Join(cfg.OutDir, "executor.py")

	script := fmt.Sprintf(`#!/usr/bin/env sh
set -eu
PY_BIN="${EASYP_PYTHON:-%s}"
if [ ! -x "$PY_BIN" ]; then
    PY_BIN="$(command -v python3)"
fi
export PYTHONPATH="%s:%s${PYTHONPATH:+:$PYTHONPATH}"
exec "$PY_BIN" "%s" "$@"
`, venvPython, cfg.OutDir, runtimeDir, execScript)

	err = os.WriteFile(execBin, []byte(script), FilePerm)
	if err != nil {
		return "", fmt.Errorf("write python executor wrapper %q: %w", execBin, err)
	}
	//nolint:gosec // Conformance executor wrapper must be executable by the owner.
	err = os.Chmod(execBin, pyExecPerm)
	if err != nil {
		return "", fmt.Errorf("chmod python executor wrapper %q: %w", execBin, err)
	}

	return execBin, nil
}
