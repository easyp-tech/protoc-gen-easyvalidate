fn main() {
    println!("cargo:rerun-if-changed=../proto/bench/v1/bench.proto");
    prost_build::Config::new()
        .compile_protos(&["../proto/bench/v1/bench.proto"], &["../proto", "../../proto"])
        .expect("compile bench.proto with prost-build");
}
