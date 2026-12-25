//! The few functions Go calls. The only import is a heartbeat: no files, clock or network.
use docxide_pdf::{Compression, ConvertOptions, convert};
use std::cell::RefCell;

thread_local! {
    static OPTIONS: RefCell<ConvertOptions> =
        RefCell::new(ConvertOptions::new().resample_pictures(false).compression(Compression::Fast));
    static OUT: RefCell<Vec<u8>> = const { RefCell::new(Vec::new()) };
    static MISSING: RefCell<Vec<u8>> = const { RefCell::new(Vec::new()) };
}

#[link(wasm_import_module = "go")]
unsafe extern "C" {
    fn tick();
}

/// Keeps the import, which guard.py calls from everywhere, in the program.
#[unsafe(no_mangle)]
extern "C" fn beat() {
    unsafe { tick() }
}

/// Room for `len` bytes, which the next `font` or `docx` call takes over.
#[unsafe(no_mangle)]
extern "C" fn room(len: usize) -> *mut u8 {
    Box::into_raw(vec![0u8; len].into_boxed_slice()).cast()
}

/// Safety: `at` and `len` come from one `room` call and are used once.
unsafe fn take(at: *mut u8, len: usize) -> Vec<u8> {
    unsafe { Box::from_raw(std::ptr::slice_from_raw_parts_mut(at, len)) }.into_vec()
}

#[unsafe(no_mangle)]
unsafe extern "C" fn font(at: *mut u8, len: usize) {
    let data = unsafe { take(at, len) };
    OPTIONS.with_borrow_mut(|o| *o = std::mem::take(o).font(data));
}

/// Converts; 1 means `out` holds a PDF, 0 an error message.
#[unsafe(no_mangle)]
unsafe extern "C" fn docx(at: *mut u8, len: usize) -> u32 {
    let data = unsafe { take(at, len) };
    let (ok, out) = match OPTIONS.with_borrow(|o| convert(&data, o)) {
        Ok(done) => {
            let names = done.missing_fonts.iter().map(|f| f.name.replace('\n', " "));
            MISSING.set(names.collect::<Vec<_>>().join("\n").into_bytes());
            (1, done.pdf)
        }
        Err(err) => (0, err.to_string().into_bytes()),
    };
    OUT.set(out);
    ok
}

/// Puts the names of the fonts the last document lacked into `out`, one a line.
#[unsafe(no_mangle)]
extern "C" fn missing() {
    OUT.set(MISSING.take());
}

#[unsafe(no_mangle)]
extern "C" fn out() -> *const u8 {
    OUT.with_borrow(|o| o.as_ptr())
}

#[unsafe(no_mangle)]
extern "C" fn out_len() -> usize {
    OUT.with_borrow(|o| o.len())
}

/// The zip reader asks for randomness; reading a document needs none, and a
/// fixed answer gives the same PDF every time.
#[unsafe(no_mangle)]
unsafe extern "Rust" fn __getrandom_v03_custom(at: *mut u8, len: usize) -> Result<(), getrandom::Error> {
    unsafe { std::ptr::write_bytes(at, 0x55, len) };
    Ok(())
}
