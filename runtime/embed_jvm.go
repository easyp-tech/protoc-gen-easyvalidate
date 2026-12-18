package runtimeembed

import "embed"

const (
	jvmJavaSrcDir   = "jvm/runtime/src/main/java/tech/easyp/validate/runtime"
	jvmKotlinSrcDir = "jvm/runtime-kotlin/src/main/kotlin/tech/easyp/validate/runtime/kotlin"
	jvmJavaRelDir   = "tech/easyp/validate/runtime"
	jvmKotlinRelDir = "tech/easyp/validate/runtime/kotlin"
)

//go:embed jvm/runtime/src/main/java/tech/easyp/validate/runtime/*.java
//go:embed jvm/runtime-kotlin/src/main/kotlin/tech/easyp/validate/runtime/kotlin/*.kt
var jvmRuntimeFS embed.FS

func jvmJavaMappings() []FileMapping {
	// Exclude EasyValidateServerInterceptor.java so runtime=inline depends only on protobuf-java.
	javaFiles := []string{
		"GencodeVersion.java",
		"FieldPathElement.java",
		"FieldViolationDetail.java",
		"Violation.java",
		"ValidationError.java",
		"ValidationException.java",
		"ValidationRuntimeException.java",
		"ValidateOptions.java",
		"ValidationState.java",
		"MessageValidator.java",
		"FormatValidators.java",
	}
	mappings := make([]FileMapping, 0, len(javaFiles))
	for _, name := range javaFiles {
		mappings = append(mappings, FileMapping{
			EmbedPath: jvmJavaSrcDir + "/" + name,
			RelPath:   jvmJavaRelDir + "/" + name,
		})
	}

	return mappings
}

func jvmKotlinMappings() []FileMapping {
	kotlinFiles := []string{
		"ValidateOptionsDsl.kt",
		"Validatable.kt",
	}
	javaMaps := jvmJavaMappings()
	mappings := make([]FileMapping, 0, len(javaMaps)+len(kotlinFiles))
	mappings = append(mappings, javaMaps...)
	for _, name := range kotlinFiles {
		mappings = append(mappings, FileMapping{
			EmbedPath: jvmKotlinSrcDir + "/" + name,
			RelPath:   jvmKotlinRelDir + "/" + name,
		})
	}

	return mappings
}

// JavaBundle returns the canonical embedded Java runtime source files for runtime=inline.
func JavaBundle() (InlineBundle, error) {
	return BundleFromFS("java", jvmRuntimeFS, jvmJavaMappings())
}

// KotlinBundle returns the canonical embedded Java+Kotlin runtime source files for runtime=inline.
func KotlinBundle() (InlineBundle, error) {
	return BundleFromFS("kotlin", jvmRuntimeFS, jvmKotlinMappings())
}
