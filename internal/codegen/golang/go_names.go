package golang

import "google.golang.org/protobuf/compiler/protogen"

// Reserved import paths used by generated *.validate.pb.go files.
// protogen.GeneratedFile.QualifiedGoIdent automatically assigns non-colliding
// package aliases, avoiding PGV issue #672 (package name collisions).
const (
	runtimePkgPath = protogen.GoImportPath("github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime")
	bytesPkgPath   = protogen.GoImportPath("bytes")
	fmtPkgPath     = protogen.GoImportPath("fmt")
	mathPkgPath    = protogen.GoImportPath("math")
	regexpPkgPath  = protogen.GoImportPath("regexp")
	slicesPkgPath  = protogen.GoImportPath("slices")
	strconvPkgPath = protogen.GoImportPath("strconv")
	stringsPkgPath = protogen.GoImportPath("strings")
	timePkgPath    = protogen.GoImportPath("time")
)

func rtIdent(g *protogen.GeneratedFile, name string) string {
	return g.QualifiedGoIdent(runtimePkgPath.Ident(name))
}

func stdIdent(g *protogen.GeneratedFile, pkg protogen.GoImportPath, name string) string {
	return g.QualifiedGoIdent(pkg.Ident(name))
}
