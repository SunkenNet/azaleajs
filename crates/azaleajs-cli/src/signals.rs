//! Ctrl-C and SIGTERM during a run: the first one stops the run gracefully (the bots leave, their teardown runs, the
//! report is written) and says so on stderr; the handler is then gone, so a second one ends the process at once.

use std::sync::Arc;
use std::sync::atomic::{AtomicI32, Ordering};

/// The write end of the self-pipe the handler writes the signal number to.
static PIPE_WRITE: AtomicI32 = AtomicI32::new(-1);

extern "C" fn on_signal(signal: libc::c_int) {
    let fd = PIPE_WRITE.load(Ordering::Relaxed);
    if fd >= 0 {
        let byte = signal as u8;
        // SAFETY: write(2) is async-signal-safe; the byte lives on this frame for the call.
        unsafe {
            libc::write(fd, (&byte as *const u8).cast(), 1);
        }
    }
}

/// Installs the handlers for SIGINT and SIGTERM: the first sets the run's stop flag.
pub fn install(shared: Arc<azaleajs_js::Shared>) {
    let mut fds = [0 as libc::c_int; 2];
    // SAFETY: pipe(2) writes two descriptors into the array passed.
    if unsafe { libc::pipe(fds.as_mut_ptr()) } != 0 {
        return;
    }
    PIPE_WRITE.store(fds[1], Ordering::Relaxed);
    let read_end = fds[0];
    let thread = std::thread::Builder::new().name("azaleajs-signals".to_owned()).spawn(move || {
        let mut byte = 0u8;
        loop {
            // SAFETY: read(2) into a one-byte buffer we own.
            let got = unsafe { libc::read(read_end, (&mut byte as *mut u8).cast(), 1) };
            if got < 0 && std::io::Error::last_os_error().kind() == std::io::ErrorKind::Interrupted {
                continue;
            }
            if got <= 0 {
                return;
            }
            break;
        }
        // SAFETY: back to the default disposition, so the next signal ends the process.
        unsafe {
            libc::signal(libc::SIGINT, libc::SIG_DFL);
            libc::signal(libc::SIGTERM, libc::SIG_DFL);
        }
        shared.stopping.store(true, Ordering::Relaxed);
        eprintln!("stopping the bots (again to quit at once)");
    });
    if thread.is_err() {
        return;
    }
    for signal in [libc::SIGINT, libc::SIGTERM] {
        // SAFETY: the handler only calls write(2).
        unsafe {
            libc::signal(signal, on_signal as *const () as libc::sighandler_t);
        }
    }
}
