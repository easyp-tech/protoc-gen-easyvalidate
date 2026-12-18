// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "BasicSwiftExample",
    platforms: [
        .macOS(.v13),
        .iOS(.v16),
        .tvOS(.v16),
        .watchOS(.v9),
    ],
    dependencies: [
        .package(path: "../.."),
        .package(url: "https://github.com/apple/swift-protobuf.git", from: "1.28.0"),
    ],
    targets: [
        // Mode 1: runtime=package (imports EasyValidateRuntime module).
        .target(
            name: "OrdersPackage",
            dependencies: [
                .product(name: "EasyValidateRuntime", package: "protoc-gen-easyvalidate"),
                .product(name: "SwiftProtobuf", package: "swift-protobuf"),
            ],
            path: "Sources/OrdersPackage"
        ),
        // Mode 2: runtime=inline (ZERO EasyValidateRuntime dependency; self-contained EasyValidateRuntime.swift).
        .target(
            name: "OrdersInline",
            dependencies: [
                .product(name: "SwiftProtobuf", package: "swift-protobuf"),
            ],
            path: "Sources/OrdersInline"
        ),
        // Mode 3: swift_prefix + swift_visibility=internal + emit_empty=false.
        .target(
            name: "CustomPrefixInternal",
            dependencies: [
                .product(name: "EasyValidateRuntime", package: "protoc-gen-easyvalidate"),
                .product(name: "SwiftProtobuf", package: "swift-protobuf"),
            ],
            path: "Sources/CustomPrefixInternal"
        ),
        .testTarget(
            name: "BasicSwiftTests",
            dependencies: [
                "OrdersPackage",
                "OrdersInline",
                "CustomPrefixInternal",
                .product(name: "EasyValidateRuntime", package: "protoc-gen-easyvalidate"),
                .product(name: "SwiftProtobuf", package: "swift-protobuf"),
            ],
            path: "Tests/BasicSwiftTests"
        ),
    ]
)
