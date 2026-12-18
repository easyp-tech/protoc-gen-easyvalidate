// swift-tools-version: 6.0
// SwiftPM resolves this repository by git tag, so EasyValidateRuntime for code
// generated with lang=swift is released together with protoc-gen-easyvalidate.
import PackageDescription

let package = Package(
    name: "protoc-gen-easyvalidate",
    platforms: [
        .macOS(.v13),
        .iOS(.v16),
        .tvOS(.v16),
        .watchOS(.v9),
    ],
    products: [
        .library(
            name: "EasyValidateRuntime",
            targets: ["EasyValidateRuntime"]
        ),
    ],
    dependencies: [
        .package(url: "https://github.com/apple/swift-protobuf.git", from: "1.28.0"),
    ],
    targets: [
        .target(
            name: "EasyValidateRuntime",
            dependencies: [
                .product(name: "SwiftProtobuf", package: "swift-protobuf"),
            ],
            path: "runtime/swift/Sources/EasyValidateRuntime"
        ),
        .testTarget(
            name: "EasyValidateRuntimeTests",
            dependencies: [
                "EasyValidateRuntime",
                .product(name: "SwiftProtobuf", package: "swift-protobuf"),
            ],
            path: "runtime/swift/Tests/EasyValidateRuntimeTests"
        ),
    ]
)
