//! `--rcvbuf`: every bot socket gets SO_RCVBUF set before it connects,
//! through azalea's connect (patches/azalea/0011-receive-buffer.diff). Linux only: what getsockopt reads back is
//! Linux's (twice what was set); macOS grows the buffer on its own once connected.
#![cfg(target_os = "linux")]

use std::os::fd::AsRawFd;

fn receive_buffer(stream: &tokio::net::TcpStream) -> i32 {
    let mut value: libc::c_int = 0;
    let mut length = std::mem::size_of::<libc::c_int>() as libc::socklen_t;
    let result = unsafe {
        libc::getsockopt(
            stream.as_raw_fd(),
            libc::SOL_SOCKET,
            libc::SO_RCVBUF,
            (&mut value as *mut libc::c_int).cast(),
            &mut length,
        )
    };
    assert_eq!(result, 0, "getsockopt");
    value
}

#[tokio::test]
async fn the_receive_buffer_is_set_before_connecting() {
    use azalea::protocol::connect::{RECEIVE_BUFFER, connect_stream};
    use std::sync::atomic::Ordering;
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    RECEIVE_BUFFER.store(0, Ordering::Relaxed);
    let default = receive_buffer(&connect_stream(&address).await.unwrap());
    azaleajs_engine::set_receive_buffer(4096);
    let small = receive_buffer(&connect_stream(&address).await.unwrap());
    RECEIVE_BUFFER.store(0, Ordering::Relaxed);
    // Linux doubles what is set (for its own bookkeeping): 4096 reads back as 8192.
    assert_eq!(small, 8192, "set: {small}, the system's: {default}");
    assert!(default > small, "the system's default ({default}) is larger than 4096");
}
