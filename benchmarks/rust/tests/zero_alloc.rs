use std::alloc::{GlobalAlloc, Layout, System};
use std::hint::black_box;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};

use easyvalidate_benchmarks_rust::{
    invalid_small_user, valid_custom_cel_order, valid_large_batch, valid_numeric_bulk,
    valid_small_user,
};

struct CountingAlloc;

static TRACKING: AtomicBool = AtomicBool::new(false);
static ALLOC_COUNT: AtomicUsize = AtomicUsize::new(0);
static ALLOC_BYTES: AtomicUsize = AtomicUsize::new(0);

// SAFETY: Delegates directly to `std::alloc::System` while atomically counting allocations.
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

fn assert_zero_alloc(label: &str, mut f: impl FnMut()) {
    // Warm up once so any OnceLock<Regex> statics are initialized outside measurement.
    f();
    ALLOC_COUNT.store(0, Ordering::SeqCst);
    ALLOC_BYTES.store(0, Ordering::SeqCst);
    TRACKING.store(true, Ordering::SeqCst);
    f();
    TRACKING.store(false, Ordering::SeqCst);
    let allocs = ALLOC_COUNT.load(Ordering::SeqCst);
    let bytes = ALLOC_BYTES.load(Ordering::SeqCst);
    assert_eq!(
        (allocs, bytes),
        (0, 0),
        "{label} performed heap allocations: {allocs} allocs, {bytes} bytes"
    );
}

#[test]
fn valid_paths_perform_zero_heap_allocations() {
    let small = valid_small_user();
    let batch = valid_large_batch();
    let cel = valid_custom_cel_order();
    let bulk = valid_numeric_bulk();

    assert_zero_alloc("SmallUser(valid)", || {
        assert!(black_box(&small).validate().is_ok());
    });
    assert_zero_alloc("LargeBatch(1000, valid)", || {
        assert!(black_box(&batch).validate().is_ok());
    });
    assert_zero_alloc("CustomCELOrder(valid)", || {
        assert!(black_box(&cel).validate().is_ok());
    });
    assert_zero_alloc("NumericBulk(10000, valid)", || {
        assert!(black_box(&bulk).validate().is_ok());
    });

    // Also verify invalid SmallUser fails with all 5 violations in validate_all().
    let bad = invalid_small_user();
    let err = bad.validate_all().unwrap_err();
    assert_eq!(err.violations.len(), 5);
    assert_eq!(bad.validate().unwrap_err().violations.len(), 1);
}
