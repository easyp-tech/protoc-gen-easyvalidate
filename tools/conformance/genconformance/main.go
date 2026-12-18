// Command genconformance compiles the official bufbuild/protovalidate conformance
// proto suites using protoc-gen-easyvalidate's real valir + celcompiler + target
// renderer pipeline and produces a standalone conformance-executor binary.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/easyp-tech/protoc-gen-easyvalidate/tools/conformance/internal/harness"
)

func main() {
	var cfg harness.Config
	flag.StringVar(&cfg.Lang, "lang", harness.DefaultLang, "target language to build conformance executor for")
	flag.StringVar(&cfg.PVDir, "pv-dir", ".tmp/protovalidate", "path to cloned bufbuild/protovalidate repo")
	flag.StringVar(&cfg.OutDir, "out-dir", ".tmp/conformance-gen", "output directory for generated conformance module")
	flag.StringVar(&cfg.ProtocGenGo, "protoc-gen-go", ".tmp/bin/protoc-gen-go", "path to protoc-gen-go binary")
	flag.StringVar(&cfg.RepoRoot, "repo-root", ".", "path to protoc-gen-easyvalidate repository root")
	flag.Parse()

	err := run(context.Background(), cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "genconformance: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg harness.Config) error {
	absRoot, err := filepath.Abs(cfg.RepoRoot)
	if err != nil {
		return fmt.Errorf("resolve repo-root %q: %w", cfg.RepoRoot, err)
	}
	absOut, err := filepath.Abs(cfg.OutDir)
	if err != nil {
		return fmt.Errorf("resolve out-dir %q: %w", cfg.OutDir, err)
	}
	absPV, err := filepath.Abs(cfg.PVDir)
	if err != nil {
		return fmt.Errorf("resolve pv-dir %q: %w", cfg.PVDir, err)
	}
	var absGenGo string
	if cfg.ProtocGenGo != "" {
		absGenGo, err = filepath.Abs(cfg.ProtocGenGo)
		if err != nil {
			return fmt.Errorf("resolve protoc-gen-go %q: %w", cfg.ProtocGenGo, err)
		}
	}

	cfg.RepoRoot = absRoot
	cfg.OutDir = absOut
	cfg.PVDir = absPV
	cfg.ProtocGenGo = absGenGo
	cfg.TestingRoot = filepath.Join(absPV, "proto", "protovalidate-testing")

	_, err = harness.DefaultRegistry().Build(ctx, cfg)
	if err != nil {
		return fmt.Errorf("build conformance executor: %w", err)
	}

	return nil
}
