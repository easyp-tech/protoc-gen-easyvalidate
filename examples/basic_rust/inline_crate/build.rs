fn main() {
    println!("cargo:rerun-if-changed=../proto/orders/v1/orders.proto");
    prost_build::Config::new()
        .compile_protos(
            &["../proto/orders/v1/orders.proto"],
            &["../proto", "../../../proto"],
        )
        .expect("compile orders.proto with prost-build");
}
