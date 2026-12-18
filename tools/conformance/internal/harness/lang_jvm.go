package harness

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/jvm"
)

const (
	jvmDockerImage = "gradle:8-jdk21"
	execScriptPerm = 0o700
	regChunkSize   = 40
)

//go:embed executor_runtime_java.java.tmpl
var javaExecutorMainSrc string

//go:embed executor_runtime_kotlin.kt.tmpl
var kotlinExecutorMainSrc string

type jvmMsgEntry struct {
	FullName      string
	JavaTypeFQN   string
	ValidatorCall string
}

// JVMRunner builds the Java or Kotlin protovalidate conformance executor.
type JVMRunner struct {
	lang string
}

// NewJavaRunner constructs a new Java conformance runner.
func NewJavaRunner() *JVMRunner {
	return &JVMRunner{lang: codegen.LangJava}
}

// NewKotlinRunner constructs a new Kotlin conformance runner.
func NewKotlinRunner() *JVMRunner {
	return &JVMRunner{lang: codegen.LangKotlin}
}

// Language implements Runner.
func (r *JVMRunner) Language() string {
	return r.lang
}

// Build compiles conformance protos with protoc (--java_out and optionally --kotlin_out)
// plus easyvalidate's JVM renderer, assembles the Gradle executor project (using native
// Gradle/JDK when available and falling back to Docker), and writes the executable wrapper.
func (r *JVMRunner) Build(ctx context.Context, cfg Config) (string, error) {
	isKotlin := r.lang == codegen.LangKotlin
	javaSrcDir := filepath.Join(cfg.OutDir, "src", "main", "java")
	if isKotlin {
		// Compile generated protobuf Java classes in a separate subproject so kotlinc
		// reads compiled bytecode instead of parsing ~200K lines of Java PSI.
		javaSrcDir = filepath.Join(cfg.OutDir, "proto-java", "src", "main", "java")
	}
	ktSrcDir := filepath.Join(cfg.OutDir, "src", "main", "kotlin")

	err := createJVMSrcDirs(javaSrcDir, ktSrcDir, isKotlin)
	if err != nil {
		return "", err
	}

	fds, err := compileJVMConformanceProtos(ctx, cfg, javaSrcDir, ktSrcDir, isKotlin)
	if err != nil {
		return "", err
	}

	compiled, err := ExtractAndCompileIR(cfg.CaseProtos, fds)
	if err != nil {
		return "", err
	}

	validatorOutDir := javaSrcDir
	if isKotlin {
		validatorOutDir = ktSrcDir
	}
	err = renderJVMValidators(r.lang, cfg.CaseProtos, fds, compiled, validatorOutDir)
	if err != nil {
		return "", err
	}

	entries := collectJVMMessageEntries(cfg.CaseProtos, compiled.FilesByPath, isKotlin)
	err = writeJVMExecutorProject(cfg, javaSrcDir, ktSrcDir, entries, compiled.CompileErrors, isKotlin)
	if err != nil {
		return "", err
	}

	err = buildJVMGradleProject(ctx, cfg.RepoRoot, cfg.OutDir)
	if err != nil {
		return "", err
	}

	execBin, err := writeJVMExecutorWrapper(cfg.RepoRoot, cfg.OutDir, r.lang)
	if err != nil {
		return "", err
	}

	fmt.Fprintf(os.Stderr, "genconformance (%s): registered %d messages (%d compile-time error messages), built %s\n",
		r.lang, len(entries), len(compiled.CompileErrors), execBin)

	return execBin, nil
}

func createJVMSrcDirs(javaSrcDir, ktSrcDir string, isKotlin bool) error {
	err := os.MkdirAll(javaSrcDir, DirPerm)
	if err != nil {
		return fmt.Errorf("create java src dir %q: %w", javaSrcDir, err)
	}
	if isKotlin {
		err = os.MkdirAll(ktSrcDir, DirPerm)
		if err != nil {
			return fmt.Errorf("create kotlin src dir %q: %w", ktSrcDir, err)
		}
	}

	return nil
}

func compileJVMConformanceProtos(
	ctx context.Context,
	cfg Config,
	javaSrcDir, _ string,
	_ bool,
) (*descriptorpb.FileDescriptorSet, error) {
	extraArgs := []string{"--java_out=" + javaSrcDir}
	allWithValidate := make([]string, 0, len(cfg.AllProtos)+1)
	allWithValidate = append(allWithValidate, cfg.AllProtos...)
	allWithValidate = append(allWithValidate, "buf/validate/validate.proto")

	return CompileDescriptors(ctx, DescriptorOptions{
		TestingRoot:     cfg.TestingRoot,
		ValProtoRoot:    ValProtoRoot(cfg.RepoRoot),
		OutDir:          cfg.OutDir,
		WorkDir:         cfg.RepoRoot,
		AllProtos:       allWithValidate,
		ExtraProtocArgs: extraArgs,
	})
}

func renderJVMValidators(
	lang string,
	caseProtos []string,
	fds *descriptorpb.FileDescriptorSet,
	compiled *CompiledIR,
	outDir string,
) error {
	plugin, parsedOpts, err := NewProtogenPlugin(caseProtos, fds, []string{"lang=" + lang, "runtime=package"})
	if err != nil {
		return err
	}

	var renderer codegen.Renderer
	if lang == codegen.LangKotlin {
		renderer = jvm.NewKotlinRenderer()
	} else {
		renderer = jvm.NewJavaRenderer()
	}

	err = renderer.Render(codegen.RenderContext{
		Plugin:      plugin,
		Options:     parsedOpts,
		FilesByPath: compiled.FilesByPath,
	}, compiled.Files)
	if err != nil {
		return fmt.Errorf("render %s conformance validators: %w", lang, err)
	}

	return WriteGeneratedFiles(outDir, plugin.Response())
}

func writeJVMExecutorProject(
	cfg Config,
	javaSrcDir, ktSrcDir string,
	entries []jvmMsgEntry,
	compileErrors map[string]string,
	isKotlin bool,
) error {
	if isKotlin {
		err := writeKotlinExecutorSources(ktSrcDir, entries, compileErrors)
		if err != nil {
			return err
		}
	} else {
		err := writeJavaExecutorSources(javaSrcDir, entries, compileErrors)
		if err != nil {
			return err
		}
	}

	return writeJVMGradleFiles(cfg.RepoRoot, cfg.OutDir, isKotlin)
}

func writeJavaExecutorSources(javaSrcDir string, entries []jvmMsgEntry, compileErrors map[string]string) error {
	pkgDir := filepath.Join(javaSrcDir, "tech", "easyp", "validate", "conformance")
	err := os.MkdirAll(pkgDir, DirPerm)
	if err != nil {
		return fmt.Errorf("create conformance java pkg dir %q: %w", pkgDir, err)
	}
	err = os.WriteFile(filepath.Join(pkgDir, "ExecutorMain.java"), []byte(javaExecutorMainSrc), FilePerm)
	if err != nil {
		return fmt.Errorf("write ExecutorMain.java: %w", err)
	}

	regSrc := buildJavaRegistrySource(entries, compileErrors)
	err = os.WriteFile(filepath.Join(pkgDir, "ExecutorRegistry.java"), []byte(regSrc), FilePerm)
	if err != nil {
		return fmt.Errorf("write ExecutorRegistry.java: %w", err)
	}

	return nil
}

func buildJavaRegistrySource(entries []jvmMsgEntry, compileErrors map[string]string) string {
	var buf bytes.Buffer
	buf.WriteString("package tech.easyp.validate.conformance;\n\n")
	buf.WriteString("import java.util.Map;\n\n")
	buf.WriteString("public final class ExecutorRegistry {\n")
	buf.WriteString("    private ExecutorRegistry() {}\n\n")
	buf.WriteString("    public static void registerAll(Map<String, ExecutorMain.Entry> reg, Map<String, String> errs) {\n")

	chunkCount := (len(entries) + regChunkSize - 1) / regChunkSize
	for chunk := range chunkCount {
		fmt.Fprintf(&buf, "        registerChunk%d(reg);\n", chunk)
	}
	buf.WriteString("        registerErrors(errs);\n")
	buf.WriteString("    }\n\n")

	for chunk := range chunkCount {
		start := chunk * regChunkSize
		end := min(start+regChunkSize, len(entries))
		fmt.Fprintf(&buf, "    private static void registerChunk%d(Map<String, ExecutorMain.Entry> reg) {\n", chunk)
		for _, ent := range entries[start:end] {
			fmt.Fprintf(
				&buf,
				"        reg.put(%s, new ExecutorMain.Entry(%s.parser(), m -> %s((%s) m)));\n",
				codegen.FormatStringLiteral(ent.FullName, codegen.LangJava),
				ent.JavaTypeFQN,
				ent.ValidatorCall,
				ent.JavaTypeFQN,
			)
		}
		buf.WriteString("    }\n\n")
	}

	errKeys := sortedMapKeys(compileErrors)
	buf.WriteString("    private static void registerErrors(Map<String, String> errs) {\n")
	for _, key := range errKeys {
		fmt.Fprintf(
			&buf,
			"        errs.put(%s, %s);\n",
			codegen.FormatStringLiteral(key, codegen.LangJava),
			codegen.FormatStringLiteral(compileErrors[key], codegen.LangJava),
		)
	}
	buf.WriteString("    }\n")
	buf.WriteString("}\n")

	return buf.String()
}

func writeKotlinExecutorSources(ktSrcDir string, entries []jvmMsgEntry, compileErrors map[string]string) error {
	pkgDir := filepath.Join(ktSrcDir, "tech", "easyp", "validate", "conformance")
	err := os.MkdirAll(pkgDir, DirPerm)
	if err != nil {
		return fmt.Errorf("create conformance kotlin pkg dir %q: %w", pkgDir, err)
	}
	err = os.WriteFile(filepath.Join(pkgDir, "ExecutorMain.kt"), []byte(kotlinExecutorMainSrc), FilePerm)
	if err != nil {
		return fmt.Errorf("write ExecutorMain.kt: %w", err)
	}

	regSrc := buildKotlinRegistrySource(entries, compileErrors)
	err = os.WriteFile(filepath.Join(pkgDir, "ExecutorRegistry.kt"), []byte(regSrc), FilePerm)
	if err != nil {
		return fmt.Errorf("write ExecutorRegistry.kt: %w", err)
	}

	return nil
}

func buildKotlinRegistrySource(entries []jvmMsgEntry, compileErrors map[string]string) string {
	var buf bytes.Buffer
	buf.WriteString("package tech.easyp.validate.conformance\n\n")
	buf.WriteString("import tech.easyp.validate.runtime.ValidateOptions\n")
	buf.WriteString("import tech.easyp.validate.runtime.ValidationState\n\n")
	buf.WriteString("public fun registerAllConformanceMessages(\n")
	buf.WriteString("    reg: MutableMap<String, Entry>,\n")
	buf.WriteString("    errs: MutableMap<String, String>,\n")
	buf.WriteString(") {\n")

	chunkCount := (len(entries) + regChunkSize - 1) / regChunkSize
	for chunk := range chunkCount {
		fmt.Fprintf(&buf, "    registerChunk%d(reg)\n", chunk)
	}
	buf.WriteString("    registerErrors(errs)\n")
	buf.WriteString("}\n\n")

	for chunk := range chunkCount {
		start := chunk * regChunkSize
		end := min(start+regChunkSize, len(entries))
		fmt.Fprintf(&buf, "private fun registerChunk%d(reg: MutableMap<String, Entry>) {\n", chunk)
		for _, ent := range entries[start:end] {
			fmt.Fprintf(
				&buf,
				"    reg[%s] = Entry(%s.parser()) { m ->\n",
				codegen.FormatStringLiteral(ent.FullName, codegen.LangKotlin),
				ent.JavaTypeFQN,
			)
			fmt.Fprintf(&buf, "        val st = ValidationState(ValidateOptions.COLLECT_ALL)\n")
			fmt.Fprintf(&buf, "        %s(m as %s, st)\n", ent.ValidatorCall, ent.JavaTypeFQN)
			fmt.Fprintf(&buf, "        st.throwIfInvalid()\n")
			fmt.Fprintf(&buf, "    }\n")
		}
		buf.WriteString("}\n\n")
	}

	errKeys := sortedMapKeys(compileErrors)
	buf.WriteString("private fun registerErrors(errs: MutableMap<String, String>) {\n")
	for _, key := range errKeys {
		fmt.Fprintf(
			&buf,
			"    errs[%s] = %s\n",
			codegen.FormatStringLiteral(key, codegen.LangKotlin),
			codegen.FormatStringLiteral(compileErrors[key], codegen.LangKotlin),
		)
	}
	buf.WriteString("}\n")

	return buf.String()
}

func writeJVMGradleFiles(repoRoot, outDir string, isKotlin bool) error {
	err := writeJVMSettingsAndProps(repoRoot, outDir, isKotlin)
	if err != nil {
		return err
	}
	if isKotlin {
		return writeJVMKotlinBuildFiles(outDir)
	}

	return writeJVMJavaBuildFile(outDir)
}

func writeJVMSettingsAndProps(repoRoot, outDir string, isKotlin bool) error {
	runtimeDir := filepath.ToSlash(filepath.Join(repoRoot, "runtime", "jvm"))
	includeProtoSub := ""
	if isKotlin {
		includeProtoSub = "include(\"proto-java\")\n"
	}
	settings := fmt.Sprintf(`import org.gradle.api.initialization.resolve.RepositoriesMode

pluginManagement {
    repositories {
        gradlePluginPortal()
        mavenCentral()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        mavenCentral()
    }
}

rootProject.name = "easyvalidate-conformance-executor"
includeBuild(%q)
%s`, runtimeDir, includeProtoSub)

	err := os.WriteFile(filepath.Join(outDir, "settings.gradle.kts"), []byte(settings), FilePerm)
	if err != nil {
		return fmt.Errorf("write conformance settings.gradle.kts: %w", err)
	}

	gradleProps := "org.gradle.jvmargs=-Xmx2g\nkotlin.daemon.jvmargs=-Xmx2g\n"
	err = os.WriteFile(filepath.Join(outDir, "gradle.properties"), []byte(gradleProps), FilePerm)
	if err != nil {
		return fmt.Errorf("write conformance gradle.properties: %w", err)
	}

	return nil
}

func writeJVMKotlinBuildFiles(outDir string) error {
	protoJavaBuild := `plugins {
    ` + "`java-library`" + `
}

dependencies {
    api("com.google.protobuf:protobuf-java:4.37.1")
}

java {
    sourceCompatibility = JavaVersion.VERSION_17
    targetCompatibility = JavaVersion.VERSION_17
}
`
	err := os.WriteFile(filepath.Join(outDir, "proto-java", "build.gradle.kts"), []byte(protoJavaBuild), FilePerm)
	if err != nil {
		return fmt.Errorf("write conformance proto-java/build.gradle.kts: %w", err)
	}

	buildKts := `import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    java
    id("org.jetbrains.kotlin.jvm") version "2.1.21"
}

dependencies {
    implementation(project(":proto-java"))
    implementation("tech.easyp:easyvalidate-runtime-kotlin:0.2.0")
    implementation("com.google.protobuf:protobuf-java:4.37.1")
    implementation("com.google.protobuf:protobuf-kotlin:4.37.1")
}

java {
    sourceCompatibility = JavaVersion.VERSION_17
    targetCompatibility = JavaVersion.VERSION_17
}

kotlin {
    compilerOptions {
        jvmTarget.set(JvmTarget.JVM_17)
    }
}

tasks.register<Sync>("assembleLibs") {
    dependsOn(tasks.jar)
    from(configurations.runtimeClasspath)
    from(tasks.jar)
    into(layout.projectDirectory.dir("libs"))
}
`
	err = os.WriteFile(filepath.Join(outDir, "build.gradle.kts"), []byte(buildKts), FilePerm)
	if err != nil {
		return fmt.Errorf("write conformance build.gradle.kts: %w", err)
	}

	return nil
}

func writeJVMJavaBuildFile(outDir string) error {
	buildKts := `plugins {
    java
}

dependencies {
    implementation("tech.easyp:easyvalidate-runtime:0.2.0")
    implementation("com.google.protobuf:protobuf-java:4.37.1")
}

java {
    sourceCompatibility = JavaVersion.VERSION_17
    targetCompatibility = JavaVersion.VERSION_17
}

tasks.register<Sync>("assembleLibs") {
    dependsOn(tasks.jar)
    from(configurations.runtimeClasspath)
    from(tasks.jar)
    into(layout.projectDirectory.dir("libs"))
}
`
	err := os.WriteFile(filepath.Join(outDir, "build.gradle.kts"), []byte(buildKts), FilePerm)
	if err != nil {
		return fmt.Errorf("write conformance build.gradle.kts: %w", err)
	}

	return nil
}

func hasNativeJVMToolchain(ctx context.Context) bool {
	_, err := exec.LookPath("gradle")
	if err != nil {
		return false
	}
	_, err = exec.LookPath("java")
	if err != nil {
		return false
	}
	err = exec.CommandContext(ctx, "java", "-version").Run()
	if err != nil {
		return false
	}

	return exec.CommandContext(ctx, "gradle", "--version").Run() == nil
}

func buildJVMGradleProject(ctx context.Context, repoRoot, outDir string) error {
	if hasNativeJVMToolchain(ctx) {
		return RunCmd(ctx, "gradle", []string{"--no-daemon", "assembleLibs", "--console=plain"}, outDir)
	}

	cacheDir := filepath.Join(repoRoot, ".tmp", "jvm-cache", "gradle")
	err := os.MkdirAll(cacheDir, DirPerm)
	if err != nil {
		return fmt.Errorf("create jvm gradle cache dir %q: %w", cacheDir, err)
	}

	dockerArgs := []string{
		"run", "--rm",
		"-v", repoRoot + ":" + repoRoot,
		"-v", cacheDir + ":/home/gradle/.gradle",
		"-w", outDir,
		jvmDockerImage,
		"gradle", "--no-daemon", "assembleLibs", "--console=plain",
	}

	return RunCmd(ctx, "docker", dockerArgs, repoRoot)
}

func writeJVMExecutorWrapper(repoRoot, outDir, lang string) (string, error) {
	execBin := ExecutorBinPath(repoRoot, lang)
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return "", fmt.Errorf("resolve absolute out dir %q: %w", outDir, err)
	}

	script := fmt.Sprintf(`#!/usr/bin/env sh
set -eu
OUT_DIR=%q
if command -v java >/dev/null 2>&1 && java -version >/dev/null 2>&1; then
    exec java -cp "$OUT_DIR/libs/*" tech.easyp.validate.conformance.ExecutorMain
fi
exec docker run --rm -i -v "$OUT_DIR:/work:ro" %s \
    java -cp "/work/libs/*" tech.easyp.validate.conformance.ExecutorMain
`, absOut, jvmDockerImage)

	err = os.WriteFile(execBin, []byte(script), FilePerm)
	if err != nil {
		return "", fmt.Errorf("write JVM executor wrapper %q: %w", execBin, err)
	}
	//nolint:gosec // Conformance executor wrapper must be executable by the owner.
	err = os.Chmod(execBin, execScriptPerm)
	if err != nil {
		return "", fmt.Errorf("chmod JVM executor wrapper %q: %w", execBin, err)
	}

	return execBin, nil
}

func collectJVMMessageEntries(
	caseProtos []string,
	filesByPath map[string]protoreflect.FileDescriptor,
	isKotlin bool,
) []jvmMsgEntry {
	var entries []jvmMsgEntry
	var walk func(fd protoreflect.FileDescriptor, msgs protoreflect.MessageDescriptors)
	walk = func(fd protoreflect.FileDescriptor, msgs protoreflect.MessageDescriptors) {
		for idx := range msgs.Len() {
			md := msgs.Get(idx)
			if md.IsMapEntry() {
				continue
			}
			entries = append(entries, jvmMsgEntry{
				FullName:      string(md.FullName()),
				JavaTypeFQN:   harnessJavaTypeFQN(md),
				ValidatorCall: harnessValidatorRef(md, isKotlin),
			})
			walk(fd, md.Messages())
		}
	}
	for _, protoPath := range caseProtos {
		fd := filesByPath[protoPath]
		if fd == nil {
			continue
		}
		walk(fd, fd.Messages())
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].FullName < entries[j].FullName })

	return entries
}

func harnessJavaPackage(fd protoreflect.FileDescriptor) string {
	if opts, ok := fd.Options().(*descriptorpb.FileOptions); ok && opts != nil {
		if jpkg := opts.GetJavaPackage(); jpkg != "" {
			return jpkg
		}
	}

	return string(fd.Package())
}

func harnessJavaMultipleFiles(fd protoreflect.FileDescriptor) bool {
	if opts, ok := fd.Options().(*descriptorpb.FileOptions); ok && opts != nil {
		return opts.GetJavaMultipleFiles()
	}

	return false
}

func harnessJavaOuterClassname(fd protoreflect.FileDescriptor) string {
	if opts, ok := fd.Options().(*descriptorpb.FileOptions); ok && opts != nil {
		if explicit := opts.GetJavaOuterClassname(); explicit != "" {
			return explicit
		}
	}
	base, _ := strings.CutSuffix(path.Base(fd.Path()), ".proto")
	camel := harnessProtoCamelCase(base)
	if harnessHasOuterConflict(fd, camel) {
		return camel + "OuterClass"
	}

	return camel
}

func harnessProtoCamelCase(input string) string {
	var out strings.Builder
	capNext := true
	for idx := range len(input) {
		ch := input[idx]
		switch {
		case ch >= 'a' && ch <= 'z':
			if capNext {
				out.WriteByte(ch - 'a' + 'A')
			} else {
				out.WriteByte(ch)
			}
			capNext = false
		case ch >= 'A' && ch <= 'Z':
			out.WriteByte(ch)
			capNext = false
		case ch >= '0' && ch <= '9':
			out.WriteByte(ch)
			capNext = true
		default:
			capNext = true
		}
	}

	return out.String()
}

func harnessHasOuterConflict(fd protoreflect.FileDescriptor, candidate string) bool {
	for idx := range fd.Enums().Len() {
		if string(fd.Enums().Get(idx).Name()) == candidate {
			return true
		}
	}
	for idx := range fd.Services().Len() {
		if string(fd.Services().Get(idx).Name()) == candidate {
			return true
		}
	}

	return harnessHasMsgConflict(fd.Messages(), candidate)
}

func harnessHasMsgConflict(msgs protoreflect.MessageDescriptors, candidate string) bool {
	for idx := range msgs.Len() {
		md := msgs.Get(idx)
		if string(md.Name()) == candidate {
			return true
		}
		for eIdx := range md.Enums().Len() {
			if string(md.Enums().Get(eIdx).Name()) == candidate {
				return true
			}
		}
		if harnessHasMsgConflict(md.Messages(), candidate) {
			return true
		}
	}

	return false
}

func harnessJavaTypeFQN(md protoreflect.MessageDescriptor) string {
	var rev []string
	var cur protoreflect.Descriptor = md
	for cur != nil {
		if _, isFile := cur.(protoreflect.FileDescriptor); isFile {
			break
		}
		rev = append(rev, string(cur.Name()))
		cur = cur.Parent()
	}
	fd := md.ParentFile()
	var segs []string
	if pkg := harnessJavaPackage(fd); pkg != "" {
		segs = append(segs, pkg)
	}
	if !harnessJavaMultipleFiles(fd) {
		segs = append(segs, harnessJavaOuterClassname(fd))
	}
	for _, name := range slices.Backward(rev) {
		segs = append(segs, name)
	}

	return strings.Join(segs, ".")
}

func harnessValidatorRef(md protoreflect.MessageDescriptor, isKotlin bool) string {
	fd := md.ParentFile()
	pkg := harnessJavaPackage(fd)
	if isKotlin {
		obj := harnessJavaOuterClassname(fd) + "ValidateSupport"
		if pkg != "" {
			return pkg + "." + obj + ".validateWithState"
		}

		return obj + ".validateWithState"
	}
	if !harnessJavaMultipleFiles(fd) {
		cls := harnessJavaOuterClassname(fd) + "Validators"
		if pkg != "" {
			return pkg + "." + cls + ".validateAll"
		}

		return cls + ".validateAll"
	}

	var rev []string
	var cur protoreflect.Descriptor = md
	for cur != nil {
		if _, isFile := cur.(protoreflect.FileDescriptor); isFile {
			break
		}
		rev = append(rev, string(cur.Name())+"Validator")
		cur = cur.Parent()
	}
	var segs []string
	if pkg != "" {
		segs = append(segs, pkg)
	}
	for _, name := range slices.Backward(rev) {
		segs = append(segs, name)
	}

	return strings.Join(segs, ".") + ".validateAll"
}

func sortedMapKeys(entries map[string]string) []string {
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	return keys
}
