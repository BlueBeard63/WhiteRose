//! Async daemon requests and live progress. Socket I/O never runs on Qt's
//! thread: a background thread keeps a connection for drive lists and "image"
//! progress events, and each action runs on its own worker thread.
#[cxx_qt::bridge]
pub mod qobject {
    unsafe extern "C++" {
        include!("cxx-qt-lib/qstring.h");
        type QString = cxx_qt_lib::QString;
    }
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        #[qml_singleton]
        #[qproperty(QString, state)]
        #[qproperty(QString, error)]
        #[qproperty(QString, progress)]
        #[qproperty(QString, ventoy)]
        #[qproperty(QString, image)]
        #[qproperty(bool, connected)]
        #[qproperty(bool, busy)]
        type Imager = super::ImagerRust;

        #[qinvokable]
        fn refresh(self: Pin<&mut Imager>);
        #[qinvokable]
        #[cxx_name = "pickImage"]
        fn pick_image(self: Pin<&mut Imager>, path: &QString);
        #[qinvokable]
        fn write(self: Pin<&mut Imager>, device: &QString, image: &QString, token: &QString);
        #[qinvokable]
        fn cancel(self: Pin<&mut Imager>);
        #[qinvokable]
        fn eject(self: Pin<&mut Imager>, device: &QString);
        #[qinvokable]
        #[cxx_name = "ventoyStatus"]
        fn ventoy_status(self: Pin<&mut Imager>, device: &QString);
        #[qinvokable]
        #[cxx_name = "ventoyInstall"]
        fn ventoy_install(self: Pin<&mut Imager>, device: &QString, token: &QString);
        #[qinvokable]
        #[cxx_name = "ventoyAdd"]
        fn ventoy_add(self: Pin<&mut Imager>, device: &QString, image: &QString);
        #[qinvokable]
        #[cxx_name = "ventoyRemove"]
        fn ventoy_remove(self: Pin<&mut Imager>, device: &QString, name: &QString);
    }
    impl cxx_qt::Threading for Imager {}
    impl cxx_qt::Initialize for Imager {}
}
use cxx_qt::{CxxQtType, Threading};
use cxx_qt_lib::{QString, QUrl};
use serde_json::{json, Value};
use std::{
    io::{BufRead, BufReader, Write},
    os::unix::net::UnixStream,
    pin::Pin,
    time::Duration,
};
use whiterose_kit::daemon;

pub struct ImagerRust {
    state: QString,
    error: QString,
    progress: QString,
    ventoy: QString,
    image: QString,
    connected: bool,
    busy: bool,
    revision: u64,
    status_generation: u64,
    status_device: String,
}
impl Default for ImagerRust {
    fn default() -> Self {
        Self {
            state: QString::from("{}"),
            error: QString::default(),
            progress: QString::from("{}"),
            ventoy: QString::from("{}"),
            image: QString::from("{}"),
            connected: false,
            busy: false,
            revision: 0,
            status_generation: 0,
            status_device: String::new(),
        }
    }
}
impl cxx_qt::Initialize for qobject::Imager {
    fn initialize(mut self: Pin<&mut Self>) {
        if let Some(path) = std::env::args().nth(1) {
            self.as_mut().pick_image(&QString::from(path.as_str()));
        }
        let thread = self.qt_thread();
        std::thread::spawn(move || loop {
            if let Ok(mut stream) = UnixStream::connect(daemon::socket_path()) {
                let _ = stream.write_all(b"{\"id\":1,\"op\":\"image_drives\"}\n");
                for line in BufReader::new(stream).lines() {
                    let Ok(line) = line else { break };
                    let Ok(v) = serde_json::from_str::<Value>(&line) else {
                        continue;
                    };
                    if v["reply"] == 1 {
                        if let Some(state) = v.get("value").cloned() {
                            if thread
                                .queue(move |mut o| {
                                    o.as_mut().receive_state(state);
                                })
                                .is_err()
                            {
                                return;
                            }
                        }
                    } else if v["event"] == "image"
                        && thread
                            .queue(move |mut o| o.as_mut().receive_progress(v))
                            .is_err()
                    {
                        return;
                    }
                }
            }
            if thread
                .queue(|mut o| o.as_mut().set_connected(false))
                .is_err()
            {
                return;
            }
            std::thread::sleep(Duration::from_secs(1));
        });
    }
}
impl qobject::Imager {
    fn receive_progress(mut self: Pin<&mut Self>, value: Value) {
        let revision = value["revision"].as_u64().unwrap_or(0);
        if revision < self.revision {
            return;
        }
        self.as_mut().rust_mut().revision = revision;
        self.as_mut()
            .set_progress(QString::from(value.to_string().as_str()));
    }
    fn receive_state(mut self: Pin<&mut Self>, state: Value) {
        if let Some(last) = state.get("last").filter(|v| v.is_object()) {
            self.as_mut().receive_progress(last.clone());
        } else if serde_json::from_str::<Value>(&self.progress.to_string())
            .is_ok_and(|p| p["running"] == true)
        {
            self.as_mut().set_progress(QString::from("{\"error\":\"The daemon restarted. Check the drive before using it.\",\"running\":false}"));
        }
        self.as_mut()
            .set_state(QString::from(state.to_string().as_str()));
        self.as_mut().set_connected(true);
    }
    pub fn refresh(self: Pin<&mut Self>) {
        let thread = self.qt_thread();
        std::thread::spawn(move || {
            let result = daemon::request(json!({"op":"image_drives"}), Duration::from_secs(10));
            let _ = thread.queue(move |mut o| {
                if let Ok(state) = result {
                    o.as_mut().receive_state(state);
                } else {
                    o.as_mut().set_connected(false);
                }
            });
        });
    }
    // A long-running action (write, Ventoy install/add): blocks in the daemon
    // until done while progress arrives on the live connection.
    fn action(mut self: Pin<&mut Self>, op: &str, args: Value, secs: u64) {
        if self.busy || !self.connected {
            return;
        }
        let op = op.to_string();
        self.as_mut().set_busy(true);
        self.as_mut().set_error(QString::default());
        let thread = self.qt_thread();
        std::thread::spawn(move || {
            let result = daemon::request(json!({"op":op,"args":args}), Duration::from_secs(secs));
            let _ = thread.queue(move |mut o| {
                if let Err(e) = result {
                    o.as_mut().set_error(QString::from(e.as_str()));
                }
                o.as_mut().set_busy(false);
                o.as_mut().refresh();
            });
        });
    }
    // Stat a chosen image file (a local path or file:// URL) so the UI can
    // show its name and size before writing.
    pub fn pick_image(mut self: Pin<&mut Self>, path: &QString) {
        let raw = path.to_string();
        let p = if raw.starts_with("file:") {
            QUrl::from(raw.as_str())
                .to_local_file()
                .map(|p| p.to_string())
                .unwrap_or_default()
        } else {
            raw
        };
        let value = match std::fs::metadata(&p) {
            Ok(m) if m.is_file() => {
                let name = std::path::Path::new(&p)
                    .file_name()
                    .map(|n| n.to_string_lossy().into_owned())
                    .unwrap_or_default();
                json!({"path":p,"name":name,"size":m.len()})
            }
            _ => json!({}),
        };
        self.as_mut()
            .set_image(QString::from(value.to_string().as_str()));
    }
    pub fn write(self: Pin<&mut Self>, device: &QString, image: &QString, token: &QString) {
        self.action(
            "image_write",
            json!({"device":device.to_string(),"image":image.to_string(),"token":token.to_string()}),
            7200,
        );
    }
    pub fn ventoy_install(self: Pin<&mut Self>, device: &QString, token: &QString) {
        self.action(
            "image_ventoy_install",
            json!({"device":device.to_string(),"token":token.to_string()}),
            1800,
        );
    }
    pub fn ventoy_add(self: Pin<&mut Self>, device: &QString, image: &QString) {
        self.action(
            "image_ventoy_add",
            json!({"device":device.to_string(),"image":image.to_string()}),
            3600,
        );
    }
    pub fn eject(mut self: Pin<&mut Self>, device: &QString) {
        let args = json!({"device":device.to_string()});
        self.as_mut().set_error(QString::default());
        let thread = self.qt_thread();
        std::thread::spawn(move || {
            let result = daemon::request(
                json!({"op":"image_eject","args":args}),
                Duration::from_secs(30),
            );
            let _ = thread.queue(move |mut o| {
                if let Err(e) = result {
                    o.as_mut().set_error(QString::from(e.as_str()));
                }
            });
        });
    }
    pub fn cancel(self: Pin<&mut Self>) {
        let thread = self.qt_thread();
        std::thread::spawn(move || {
            let _ = daemon::request(json!({"op":"image_cancel"}), Duration::from_secs(5));
            let _ = thread.queue(|_o| {});
        });
    }
    pub fn ventoy_remove(mut self: Pin<&mut Self>, device: &QString, name: &QString) {
        if self.busy {
            return;
        }
        let args = json!({"device":device.to_string(),"name":name.to_string()});
        let dev = QString::from(device.to_string().as_str());
        self.as_mut().set_error(QString::default());
        let thread = self.qt_thread();
        std::thread::spawn(move || {
            let result = daemon::request(
                json!({"op":"image_ventoy_remove","args":args}),
                Duration::from_secs(30),
            );
            let _ = thread.queue(move |mut o| {
                if let Err(e) = result {
                    o.as_mut().set_error(QString::from(e.as_str()));
                }
                o.as_mut().ventoy_status(&dev);
            });
        });
    }
    pub fn ventoy_status(mut self: Pin<&mut Self>, device: &QString) {
        let dev = device.to_string();
        if self.status_device != dev {
            self.as_mut().rust_mut().status_device = dev;
            self.as_mut().set_ventoy(QString::from("{}"));
        }
        self.as_mut().rust_mut().status_generation += 1;
        let generation = self.status_generation;
        let args = json!({"device":device.to_string()});
        let thread = self.qt_thread();
        std::thread::spawn(move || {
            let result = daemon::request(
                json!({"op":"image_ventoy_status","args":args}),
                Duration::from_secs(30),
            );
            let _ = thread.queue(move |mut o| {
                if generation != o.status_generation {
                    return;
                }
                if let Ok(v) = result {
                    o.as_mut().set_ventoy(QString::from(v.to_string().as_str()));
                }
            });
        });
    }
}
