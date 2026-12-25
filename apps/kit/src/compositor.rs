//! Requests to the WhiteRose compositor ($WHITEROSE_SOCKET, set for every
//! process in a WhiteRose session): one line of JSON, nothing back.

use std::{
    io::{Read, Write},
    os::unix::net::UnixStream,
    path::{Path, PathBuf},
    time::{Duration, Instant},
};

/// The compositor's socket, outside a WhiteRose session none.
pub fn socket_path() -> Option<PathBuf> {
    std::env::var_os("WHITEROSE_SOCKET").map(PathBuf::from)
}

/// How long the connection stays open after the request: the compositor
/// first writes its state to a new client, and a client already gone by
/// then is dropped before its request is read.
const LINGER: Duration = Duration::from_secs(2);

/// Sends `request` (one line of JSON) to the compositor at `path`, on a
/// thread of its own so the UI never waits. False if it can't connect.
pub fn send(path: &Path, request: &str) -> bool {
    let Ok(mut stream) = UnixStream::connect(path) else {
        return false;
    };
    let line = format!("{}\n", request.trim_end());
    std::thread::spawn(move || {
        let _ = stream.set_write_timeout(Some(LINGER));
        if stream.write_all(line.as_bytes()).is_ok() {
            // Drain the initial state instead of leaving it unread. A large
            // window list otherwise fills the socket and gets us disconnected
            // before the compositor reads the launch request.
            let deadline = Instant::now() + LINGER;
            let mut discard = [0u8; 8192];
            while let Some(left) = deadline
                .checked_duration_since(Instant::now())
                .filter(|d| !d.is_zero())
            {
                if stream.set_read_timeout(Some(left)).is_err()
                    || !matches!(stream.read(&mut discard), Ok(n) if n > 0)
                {
                    break;
                }
            }
        }
    });
    true
}

/// Route launches through the session's scope owner, never through a Files
/// process's cgroup. Ok(false) only outside WhiteRose; an unavailable session
/// socket is an error, not permission to silently lose app isolation.
pub fn launch(app_id: &str, argv: &[String], cwd: &str) -> Result<bool, String> {
    let Some(path) = socket_path() else {
        return Ok(false);
    };
    let request = serde_json::json!({"cmd":"launch","app_id":app_id,"argv":argv,"cwd":cwd});
    if send(&path, &request.to_string()) {
        Ok(true)
    } else {
        Err("The desktop isn't available to start this app".into())
    }
}
/// Asks for the snap layout picker under the pointer (a WhiteRose app's
/// maximize button was hovered). False outside WhiteRose.
pub fn snap_picker() -> bool {
    socket_path().is_some_and(|p| send(&p, r#"{"cmd":"snap_picker","under_pointer":true}"#))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::scratch::Scratch;
    use std::{io::BufRead, os::unix::net::UnixListener};

    #[test]
    fn sends_one_line_and_waits_for_the_compositor() {
        let dir = Scratch::new("kit-compositor");
        let path = dir.join("sock");
        let _ = std::fs::remove_file(&path);
        let listener = UnixListener::bind(&path).unwrap();
        assert!(send(&path, r#"{"cmd":"snap_picker","under_pointer":true}"#));
        let (stream, _) = listener.accept().unwrap();
        // The compositor writes its state first: the kit is still there.
        (&stream).write_all(b"{\"event\":\"focus\"}\n").unwrap();
        let mut line = String::new();
        std::io::BufReader::new(&stream)
            .read_line(&mut line)
            .unwrap();
        assert_eq!(line, "{\"cmd\":\"snap_picker\",\"under_pointer\":true}\n");
        assert!(!send(&dir.join("nothing"), "{}"), "no compositor there");
    }
}
