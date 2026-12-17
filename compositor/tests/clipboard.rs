//! Clipboard history with a real client copying through wl_data_device.

mod common;

use common::*;
use wayland_client::{
    delegate_noop,
    protocol::{
        wl_data_device::{self, WlDataDevice},
        wl_data_device_manager::WlDataDeviceManager,
        wl_data_offer::WlDataOffer,
        wl_data_source::{self, WlDataSource},
        wl_seat::WlSeat,
    },
    Connection, Dispatch, QueueHandle,
};
use wayland_protocols_wlr::data_control::v1::client::{
    zwlr_data_control_device_v1::{self, ZwlrDataControlDeviceV1},
    zwlr_data_control_manager_v1::ZwlrDataControlManagerV1,
    zwlr_data_control_offer_v1::ZwlrDataControlOfferV1,
    zwlr_data_control_source_v1::{self, ZwlrDataControlSourceV1},
};
use whiterose_wm::clipboard::Content;

delegate_noop!(App: ignore ZwlrDataControlManagerV1);
delegate_noop!(App: ignore ZwlrDataControlOfferV1);
impl Dispatch<ZwlrDataControlDeviceV1, ()> for App {
    fn event(
        _: &mut Self,
        _: &ZwlrDataControlDeviceV1,
        _: zwlr_data_control_device_v1::Event,
        _: &(),
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
    }
    wayland_client::event_created_child!(App, ZwlrDataControlDeviceV1, [
        zwlr_data_control_device_v1::EVT_DATA_OFFER_OPCODE => (ZwlrDataControlOfferV1, ()),
    ]);
}
impl Dispatch<ZwlrDataControlSourceV1, Payload> for App {
    fn event(
        _: &mut Self,
        _: &ZwlrDataControlSourceV1,
        event: zwlr_data_control_source_v1::Event,
        data: &Payload,
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        if let zwlr_data_control_source_v1::Event::Send { fd, .. } = event {
            use std::io::Write;
            let _ = std::fs::File::from(fd).write_all(data.0);
        }
    }
}

#[test]
fn windowless_clipboard_helpers_offer_text_for_direct_paste() {
    use std::{
        io::Read,
        os::{fd::AsFd, unix::net::UnixStream},
        time::Duration,
    };
    let mut h = Headless::new(true);
    h.drive(|conn, ask| {
        let mut helper = Client::connect(&conn);
        let (globals, _) = wayland_client::globals::registry_queue_init::<App>(&conn).unwrap();
        let manager: ZwlrDataControlManagerV1 =
            globals.bind(&helper.queue.handle(), 1..=2, ()).expect("wl-copy protocol");
        let device = manager.get_data_device(&helper.seat, &helper.queue.handle(), ());
        let source = manager.create_data_source(&helper.queue.handle(), Payload(b"windowless OpenCode copy"));
        source.offer("text/plain".into());
        device.set_selection(Some(&source));
        for _ in 0..5 {
            helper.queue.roundtrip(&mut helper.app).unwrap();
            std::thread::sleep(Duration::from_millis(40));
        }
        source.destroy();
        device.destroy();
        helper.queue.roundtrip(&mut helper.app).unwrap();
        let socket = ask.run(|s| runtime_dir().join(&s.socket_name));
        let target_conn = Connection::from_socket(UnixStream::connect(socket).unwrap()).unwrap();
        let mut target = Client::connect(&target_conn);
        let (globals, _) = wayland_client::globals::registry_queue_init::<App>(&target_conn).unwrap();
        let manager: WlDataDeviceManager = globals.bind(&target.queue.handle(), 1..=3, ()).unwrap();
        let _device = manager.get_data_device(&target.seat, &target.queue.handle(), ());
        target.open_window();
        target.queue.roundtrip(&mut target.app).unwrap();
        let offer = target.app.clipboard_offer.as_ref().expect("clipboard without opening history");
        let (mut reader, writer) = UnixStream::pair().unwrap();
        reader.set_read_timeout(Some(Duration::from_secs(2))).unwrap();
        offer.receive("text/plain".into(), writer.as_fd());
        target.queue.roundtrip(&mut target.app).unwrap();
        drop(writer);
        let mut text = String::new();
        reader.read_to_string(&mut text).unwrap();
        assert_eq!(text, "windowless OpenCode copy");
    });
}

/// What the copying app hands over when the compositor asks.
struct Payload(&'static [u8]);

#[test]
fn real_wl_clipboard_helpers_copy_and_paste_without_a_window_or_history_picker() {
    use std::{
        process::{Command, Stdio},
        time::{Duration, Instant},
    };
    if Command::new("wl-copy").arg("--version").output().is_err()
        || Command::new("wl-paste").arg("--version").output().is_err()
    {
        eprintln!("wl-clipboard not installed: skipping real helper smoke test");
        return;
    }
    let mut h = Headless::new(true);
    h.drive(|_, ask| {
        let socket = ask.run(|s| runtime_dir().join(&s.socket_name));
        let text = "OpenCode → clipboard\nsecond line\n";
        let mut copy = Command::new("wl-copy")
            .args(["--foreground", "--type", "text/plain;charset=utf-8", text])
            .env("WAYLAND_DISPLAY", &socket)
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .spawn()
            .expect("start wl-copy on the TEST compositor");
        let deadline = Instant::now() + Duration::from_secs(3);
        loop {
            if let Some(status) = copy.try_wait().unwrap() {
                assert!(status.success(), "wl-copy failed: {status}");
                break;
            }
            if Instant::now() >= deadline {
                let _ = copy.kill();
                let _ = copy.wait();
                panic!("wl-copy was not captured and retained by the compositor");
            }
            std::thread::sleep(Duration::from_millis(10));
        }
        // wl-copy has EXITED. No source window or SUPER+V picker is needed.
        let paste = Command::new("wl-paste")
            .args(["--no-newline", "--type", "text/plain;charset=utf-8"])
            .env("WAYLAND_DISPLAY", &socket)
            .output()
            .expect("start wl-paste on the TEST compositor");
        assert!(paste.status.success(), "wl-paste: {}", String::from_utf8_lossy(&paste.stderr));
        assert_eq!(String::from_utf8(paste.stdout).unwrap(), text);
    });
}

impl Dispatch<WlDataSource, Payload> for App {
    fn event(
        _: &mut Self,
        _: &WlDataSource,
        event: wl_data_source::Event,
        data: &Payload,
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        if let wl_data_source::Event::Send { fd, .. } = event {
            use std::io::Write;
            let mut f = std::fs::File::from(fd);
            let _ = f.write_all(data.0);
        }
    }
}
impl Dispatch<WlDataDevice, ()> for App {
    fn event(
        app: &mut Self,
        _: &WlDataDevice,
        event: wl_data_device::Event,
        _: &(),
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        if let wl_data_device::Event::Selection { id } = event {
            app.clipboard_offer = id;
        }
    }
    wayland_client::event_created_child!(App, WlDataDevice, [
        wl_data_device::EVT_DATA_OFFER_OPCODE => (WlDataOffer, ()),
    ]);
}
delegate_noop!(App: ignore WlDataDeviceManager);
impl Dispatch<WlDataOffer, ()> for App {
    fn event(
        app: &mut Self,
        _: &WlDataOffer,
        event: wayland_client::protocol::wl_data_offer::Event,
        _: &(),
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        if let wayland_client::protocol::wl_data_offer::Event::Offer { mime_type } = event {
            app.clipboard_mimes.push(mime_type);
        }
    }
}

fn copy(c: &mut Client, conn: &Connection, mimes: &[&str], data: &'static [u8]) -> WlDataSource {
    let (globals, _) = wayland_client::globals::registry_queue_init::<App>(conn).unwrap();
    let qh = c.queue.handle();
    let manager: WlDataDeviceManager = globals.bind(&qh, 1..=3, ()).unwrap();
    let seat: WlSeat = globals.bind(&qh, 1..=7, ()).unwrap();
    let device = manager.get_data_device(&seat, &qh, ());
    let source = manager.create_data_source(&qh, Payload(data));
    for m in mimes {
        source.offer(m.to_string());
    }
    device.set_selection(Some(&source), 0);
    // Let the compositor ask for the data, then let its worker read it.
    for _ in 0..5 {
        c.queue.roundtrip(&mut c.app).unwrap();
        std::thread::sleep(std::time::Duration::from_millis(40));
    }
    source
}

#[test]
fn copied_terminal_text_pastes_into_another_client_without_history() {
    use std::{
        io::Read,
        os::{fd::AsFd, unix::net::UnixStream},
        time::Duration,
    };
    let mut h = Headless::new(true);
    h.drive(|conn, ask| {
        let mut source = Client::connect(&conn);
        source.open_window();
        let copied = copy(&mut source, &conn, &["text/plain;charset=utf-8", "text/plain"], b"OpenCode\ncopied text");
        // The old terminal source can go away; no SUPER+V/history request.
        copied.destroy();
        source.queue.roundtrip(&mut source.app).unwrap();
        let socket = ask.run(|s| runtime_dir().join(&s.socket_name));
        let target_conn = Connection::from_socket(UnixStream::connect(socket).unwrap()).unwrap();
        let mut target = Client::connect(&target_conn);
        let (globals, _) = wayland_client::globals::registry_queue_init::<App>(&target_conn).unwrap();
        let manager: WlDataDeviceManager = globals.bind(&target.queue.handle(), 1..=3, ()).unwrap();
        let _device = manager.get_data_device(&target.seat, &target.queue.handle(), ());
        target.open_window();
        target.queue.roundtrip(&mut target.app).unwrap();
        let offer = target.app.clipboard_offer.as_ref().expect("new focused client gets the clipboard");
        let (mut reader, writer) = UnixStream::pair().unwrap();
        reader.set_read_timeout(Some(Duration::from_secs(2))).unwrap();
        offer.receive("text/plain;charset=utf-8".into(), writer.as_fd());
        target.queue.roundtrip(&mut target.app).unwrap();
        drop(writer);
        let mut text = String::new();
        reader.read_to_string(&mut text).unwrap();
        assert_eq!(text, "OpenCode\ncopied text");
    });
}

#[test]
fn copied_text_is_recorded_and_secrets_are_not() {
    let mut h = Headless::new(true);
    h.state.clipboard_clear();
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            c.open_window(); // apps need keyboard focus to set the clipboard
            copy(&mut c, &conn, &["text/plain;charset=utf-8", "text/plain"], b"hello from a real client");
            copy(&mut c, &conn, &["text/plain", "x-kde-passwordManagerHint"], b"hunter2");
        },
        |state, ()| {
            let texts: Vec<&str> = state
                .clipboard
                .entries
                .iter()
                .filter_map(|e| match &e.content {
                    Content::Text { text } => Some(text.as_str()),
                    _ => None,
                })
                .collect();
            assert_eq!(texts, vec!["hello from a real client"], "the password-manager copy must not be stored");
            // Saved to disk.
            let saved = std::fs::read_to_string(state.clipboard_dir.join("history.json")).unwrap();
            assert!(saved.contains("hello from a real client") && !saved.contains("hunter2"));
        },
    );
}

// After a copy the compositor holds the selection itself, so a later
// Ctrl+V pastes it even once the app that copied has gone.
#[test]
fn a_copy_is_held_by_the_compositor_so_a_later_paste_works() {
    use smithay::wayland::selection::data_device::current_data_device_selection_userdata;
    use whiterose_wm::clipboard_capture::Offer;
    let mut h = Headless::new(true);
    h.state.clipboard_clear();
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            c.open_window();
            copy(&mut c, &conn, &["text/plain;charset=utf-8", "text/plain"], b"paste me later");
        },
        |state, ()| {
            let owned = current_data_device_selection_userdata(&state.seat)
                .map(|o| matches!(&*o, Offer::Data(_)))
                .unwrap_or(false);
            assert!(owned, "the compositor should own the selection so Ctrl+V works after the source is gone");
        },
    );
}

#[test]
fn copied_files_are_stored_as_paths() {
    let mut h = Headless::new(true);
    h.state.clipboard_clear();
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            c.open_window();
            copy(&mut c, &conn, &["x-special/gnome-copied-files", "text/uri-list"], b"file:///tmp/a%20b.txt\r\n");
        },
        |state, ()| {
            assert_eq!(
                state.clipboard.entries.first().map(|e| e.content.clone()),
                Some(Content::Files { paths: vec!["/tmp/a b.txt".into()] })
            );
        },
    );
}

#[test]
fn retaining_a_copy_preserves_rich_and_application_specific_formats() {
    use smithay::wayland::selection::data_device::current_data_device_selection_userdata;
    use whiterose_wm::clipboard_capture::Offer;
    for mimes in [
        vec!["text/plain", "text/html", "application/x-libreoffice-test"],
        vec!["text/uri-list", "x-special/gnome-copied-files"],
    ] {
        let expected = mimes.iter().map(|m| m.to_string()).collect::<Vec<_>>();
        let mut h = Headless::new(true);
        h.run(
            move |conn| {
                let mut c = Client::connect(&conn);
                c.open_window();
                copy(&mut c, &conn, &mimes, b"cut\nfile:///tmp/example.txt\n");
            },
            |state, ()| {
                let owned = current_data_device_selection_userdata(&state.seat).unwrap();
                let Offer::Data(payloads) = &*owned else { panic!("copy wasn't retained") };
                for mime in expected {
                    let bytes = payloads.iter().find(|(m, _)| *m == mime).expect("original MIME type");
                    assert_eq!(bytes.1, b"cut\nfile:///tmp/example.txt\n", "original bytes, including cut semantics");
                }
            },
        );
    }
}
