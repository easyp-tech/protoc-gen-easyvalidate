package runtimeembed

import "embed"

//go:embed python/easyp_validate_runtime/*.py python/easyp_validate_runtime/py.typed
var pythonRuntimeFS embed.FS

// PythonBundle returns the canonical embedded Python runtime package used when
// generating Python validators with runtime=inline.
func PythonBundle() (InlineBundle, error) {
	return BundleFromFS("python", pythonRuntimeFS, []FileMapping{
		{
			EmbedPath: "python/easyp_validate_runtime/__init__.py",
			RelPath:   "_easyvalidate_runtime/__init__.py",
		},
		{
			EmbedPath: "python/easyp_validate_runtime/errors.py",
			RelPath:   "_easyvalidate_runtime/errors.py",
		},
		{
			EmbedPath: "python/easyp_validate_runtime/formats.py",
			RelPath:   "_easyvalidate_runtime/formats.py",
		},
		{
			EmbedPath: "python/easyp_validate_runtime/grpc.py",
			RelPath:   "_easyvalidate_runtime/grpc.py",
		},
		{
			EmbedPath: "python/easyp_validate_runtime/options.py",
			RelPath:   "_easyvalidate_runtime/options.py",
		},
		{
			EmbedPath: "python/easyp_validate_runtime/state.py",
			RelPath:   "_easyvalidate_runtime/state.py",
		},
		{
			EmbedPath: "python/easyp_validate_runtime/version.py",
			RelPath:   "_easyvalidate_runtime/version.py",
		},
		{
			EmbedPath: "python/easyp_validate_runtime/py.typed",
			RelPath:   "_easyvalidate_runtime/py.typed",
		},
	})
}
