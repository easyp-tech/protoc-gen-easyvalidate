plugins {
    java
    application
}

dependencies {
    implementation("tech.easyp:easyvalidate-runtime:0.2.0")
    implementation("build.buf:protovalidate:1.4.0")
    implementation("com.google.protobuf:protobuf-java:4.37.1")
    implementation("org.openjdk.jmh:jmh-core:1.37")
    annotationProcessor("org.openjdk.jmh:jmh-generator-annprocess:1.37")
}

sourceSets {
    main {
        java.srcDir("src/generated/java")
    }
}

java {
    sourceCompatibility = JavaVersion.VERSION_17
    targetCompatibility = JavaVersion.VERSION_17
}

application {
    mainClass.set("tech.easyp.validate.bench.ValidateBenchmarks")
}

tasks.withType<JavaCompile>().configureEach {
    options.encoding = "UTF-8"
}
