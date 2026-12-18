// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "EasyValidateBenchSwift",
    platforms: [
        .macOS(.v13),
    ],
    dependencies: [
        .package(path: "../.."),
        .package(url: "https://github.com/apple/swift-protobuf.git", from: "1.28.0"),
    ],
    targets: [
        .executableTarget(
            name: "BenchSwift",
            dependencies: [
                .product(name: "EasyValidateRuntime", package: "protoc-gen-easyvalidate"),
                .product(name: "SwiftProtobuf", package: "swift-protobuf"),
            ],
            path: "Sources/BenchSwift"
        ),
    ],
    swiftLanguageModes: [.v6]
)
