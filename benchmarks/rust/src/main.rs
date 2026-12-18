use std::alloc::{GlobalAlloc, Layout, System};
use std::hint::black_box;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::time::Instant;

use easyvalidate_benchmarks_rust::{
    invalid_small_user, valid_custom_cel_order, valid_large_batch, valid_numeric_bulk,
    valid_small_user,
};
use easyvalidate_runtime::{is_email, is_ipv6, is_uuid};

struct CountingAlloc;

static TRACKING: AtomicBool = AtomicBool::new(false);
static ALLOC_COUNT: AtomicUsize = AtomicUsize::new(0);
static ALLOC_BYTES: AtomicUsize = AtomicUsize::new(0);

// SAFETY: Delegates directly to `std::alloc::System` while atomically recording counts.
unsafe impl GlobalAlloc for CountingAlloc {
    unsafe fn alloc(&self, layout: Layout) -> *mut u8 {
        if TRACKING.load(Ordering::Relaxed) {
            ALLOC_COUNT.fetch_add(1, Ordering::Relaxed);
            ALLOC_BYTES.fetch_add(layout.size(), Ordering::Relaxed);
        }
        unsafe { System.alloc(layout) }
    }

    unsafe fn dealloc(&self, ptr: *mut u8, layout: Layout) {
        unsafe { System.dealloc(ptr, layout) }
    }

    unsafe fn realloc(&self, ptr: *mut u8, layout: Layout, new_size: usize) -> *mut u8 {
        if TRACKING.load(Ordering::Relaxed) {
            ALLOC_COUNT.fetch_add(1, Ordering::Relaxed);
            ALLOC_BYTES.fetch_add(new_size, Ordering::Relaxed);
        }
        unsafe { System.realloc(ptr, layout, new_size) }
    }
}

#[global_allocator]
static GLOBAL: CountingAlloc = CountingAlloc;

fn measure_allocs<R>(mut f: impl FnMut() -> R) -> (usize, usize) {
    // Warm up once (initializes OnceLock<Regex> statics).
    black_box(f());
    ALLOC_COUNT.store(0, Ordering::SeqCst);
    ALLOC_BYTES.store(0, Ordering::SeqCst);
    TRACKING.store(true, Ordering::SeqCst);
    black_box(f());
    TRACKING.store(false, Ordering::SeqCst);
    (
        ALLOC_COUNT.load(Ordering::SeqCst),
        ALLOC_BYTES.load(Ordering::SeqCst),
    )
}

fn bench<R>(name: &str, iters: u64, rounds: usize, mut f: impl FnMut() -> R) {
    let (allocs, bytes) = measure_allocs(&mut f);
    // Warm up caches.
    let warmup = (iters / 10).max(10);
    for _ in 0..warmup {
        black_box(f());
    }

    let mut samples_ns = Vec::with_capacity(rounds);
    for _ in 0..rounds {
        let start = Instant::now();
        for _ in 0..iters {
            black_box(f());
        }
        let elapsed_ns = start.elapsed().as_nanos() as f64 / iters as f64;
        samples_ns.push(elapsed_ns);
    }
    samples_ns.sort_by(|a, b| a.total_cmp(b));
    let median_ns = samples_ns[rounds / 2];
    let ops_per_sec = 1e9 / median_ns;
    println!(
        "{name:<32} {median_ns:>10.2} ns/op  {ops_per_sec:>13.0} ops/s  {allocs:>4} allocs/op  {bytes:>6} B/op"
    );
}

fn main() {
    let small_ok = valid_small_user();
    let small_bad = invalid_small_user();
    let batch_ok = valid_large_batch();
    let cel_ok = valid_custom_cel_order();
    let bulk_ok = valid_numeric_bulk();

    let sample_uuid = "550e8400-e29b-41d4-a716-446655440000";
    let sample_email = "alice.smith@example.com";
    let sample_ipv6 = "2001:0db8:85a3:0000:0000:8a2e:0370:7334";
    let sample_utf8 = "Привет, 🌍 EasyValidate Rust!";

    println!(
        "{:<32} {:>16}  {:>19}  {:>14}  {:>11}",
        "Benchmark", "Median", "Throughput", "Allocs", "Bytes"
    );
    println!("{}", "-".repeat(100));

    bench("SmallUser(valid)", 1_000_000, 5, || {
        small_ok.validate().is_ok()
    });
    bench("SmallUser(invalid fail-fast)", 200_000, 5, || {
        small_bad.validate().is_err()
    });
    bench("SmallUser(invalid all)", 100_000, 5, || {
        small_bad.validate_all().is_err()
    });
    bench("LargeBatch(1000, valid)", 2_000, 5, || {
        batch_ok.validate().is_ok()
    });
    bench("CustomCELOrder(3 CEL, valid)", 1_000_000, 5, || {
        cel_ok.validate().is_ok()
    });
    bench("NumericBulk(10000, valid)", 50_000, 5, || {
        bulk_ok.validate().is_ok()
    });

    println!("{}", "-".repeat(100));
    bench("micro/is_uuid", 2_000_000, 5, || {
        is_uuid(black_box(sample_uuid))
    });
    bench("micro/is_email", 2_000_000, 5, || {
        is_email(black_box(sample_email))
    });
    bench("micro/is_ipv6", 2_000_000, 5, || {
        is_ipv6(black_box(sample_ipv6))
    });
    bench("micro/utf8_chars_count", 2_000_000, 5, || {
        black_box(sample_utf8).chars().count()
    });
    bench("micro/utf8_byte_len", 2_000_000, 5, || {
        black_box(sample_utf8).len()
    });
}
