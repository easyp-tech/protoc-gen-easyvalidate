import org.gradle.api.initialization.resolve.RepositoriesMode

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

rootProject.name = "easyvalidate-runtime-jvm"

include("easyvalidate-runtime", "easyvalidate-runtime-kotlin")
project(":easyvalidate-runtime").projectDir = file("runtime")
project(":easyvalidate-runtime-kotlin").projectDir = file("runtime-kotlin")
