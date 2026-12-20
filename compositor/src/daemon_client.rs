//! The compositor's connection to whiterosed (this session's settings
//! daemon): it follows the display settings ("displays", and a layout being
//! tried out, "displays.test"), the keyboard and shortcut settings
//! (keyboard.rs) and the window layouts (tiling.rs), and applies changes
//! live. Reconnects if the
//! daemon restarts; works without one (built-in defaults).

use std::{
    io::{ErrorKind, Read, Write},
    os::unix::net::UnixStream,
    time::Duration,
};

use serde_json::Value;
use smithay::reexports::calloop::{
    generic::Generic,
    timer::{TimeoutAction, Timer},
    Interest, Mode, PostAction,
};

use crate::{display_config::Displays, state::WhiteRose};

/// A layout on trial: shown until `until` (unix ms) unless confirmed.
#[derive(Debug, Clone, PartialEq)]
pub struct Trial {
    pub config: Displays,
    pub until: u64,
}

pub fn now_ms() -> u64 {
    std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_millis() as u64).unwrap_or(0)
}

/// Parses "displays.test" (null or {config, until}).
pub fn parse_trial(v: &Value) -> Option<Trial> {
    let config = serde_json::from_value(v.get("config")?.clone()).ok()?;
    Some(Trial { config, until: v.get("until")?.as_f64()? as u64 })
}

impl WhiteRose {
    /// Connects now, and again whenever the connection is lost.
    pub fn connect_daemon(&mut self) {
        let Ok(stream) = UnixStream::connect(&self.daemon_socket) else {
            self.retry_daemon();
            return;
        };
        if stream.set_nonblocking(true).is_err() {
            self.retry_daemon();
            return;
        }
        let Ok(reader) = stream.try_clone() else { return };
        self.daemon = Some(stream);
        tracing::info!("connected to whiterosed");
        // What was asked for while it wasn't there.
        for req in std::mem::take(&mut self.daemon_waiting) {
            self.daemon_request(req);
        }
        let mut buf = Vec::new();
        let inserted =
            self.loop_handle.insert_source(Generic::new(reader, Interest::READ, Mode::Level), move |_, r, state| {
                let mut chunk = [0u8; 16384];
                loop {
                    // Safety: the stream is owned by this source and outlives the call.
                    match unsafe { r.get_mut() }.read(&mut chunk) {
                        Ok(0) => {
                            tracing::warn!("whiterosed went away; using the last settings");
                            state.daemon = None;
                            state.retry_daemon();
                            return Ok(PostAction::Remove);
                        }
                        Ok(n) => {
                            buf.extend_from_slice(&chunk[..n]);
                            while let Some(i) = buf.iter().position(|&b| b == b'\n') {
                                let line: Vec<u8> = buf.drain(..=i).collect();
                                if let Ok(v) = serde_json::from_slice::<Value>(&line) {
                                    state.daemon_message(&v);
                                }
                            }
                            if buf.len() > 8 << 20 {
                                buf.clear(); // a runaway line: drop it
                            }
                        }
                        Err(e) if e.kind() == ErrorKind::WouldBlock => return Ok(PostAction::Continue),
                        Err(_) => {
                            state.daemon = None;
                            state.retry_daemon();
                            return Ok(PostAction::Remove);
                        }
                    }
                }
            });
        if inserted.is_err() {
            self.daemon = None;
        }
    }

    fn retry_daemon(&mut self) {
        let _ = self.loop_handle.insert_source(Timer::from_duration(Duration::from_secs(2)), |_, _, state| {
            if state.daemon.is_none() {
                state.connect_daemon();
            }
            TimeoutAction::Drop
        });
    }

    /// Sends a request (no reply expected). While whiterosed isn't
    /// connected (it starts after us, or is restarting) the request waits,
    /// and goes when it connects; a later one for the same setting replaces it.
    pub fn daemon_request(&mut self, req: Value) {
        let Some(s) = self.daemon.as_mut() else {
            self.daemon_waiting.retain(|w| w.get("key") != req.get("key") || req.get("key").is_none());
            self.daemon_waiting.push(req);
            return;
        };
        let mut line = req.to_string();
        line.push('\n');
        if s.write_all(line.as_bytes()).is_err() {
            self.daemon = None;
            self.daemon_waiting.push(req);
        }
    }

    /// A message from whiterosed (settings). Also driven by tests.
    pub fn daemon_message(&mut self, v: &Value) {
        let (mut displays, mut keyboard, mut shortcuts, mut idle, mut layout) = (false, false, false, false, false);
        let mut take = |state: &mut WhiteRose, key: &str, value: &Value| {
            displays |= state.set_display_setting(key, value);
            idle |= state.idle_setting(key, value);
            // A per-activity key: the current activity's value of it.
            let own = state.activities_setting(key, value);
            layout |= state.layout_setting(key, own.as_ref().unwrap_or(value));
            state.rules_setting(key, value);
            state.pointer_setting(key, value);
            shortcuts |= state.scratchpads_setting(key, value);
            state.switcher_setting(key, value);
            state.animation_setting(key, value);
            state.gestures_setting(key, value);
            state.overview_setting(key, value);
            if key == "windows.workspaces.dynamic" {
                state.dynamic_workspaces = value.as_bool().unwrap_or(false);
            }
            // Apps kept running when memory runs out (app_scope.rs).
            if key == "memory.protected" {
                state.memory_protected = serde_json::from_value(value.clone()).unwrap_or_default();
            }
            if key == "privacy.clipboardHistory" {
                state.clipboard_generation = state.clipboard_generation.wrapping_add(1);
                state.clipboard_history_on = value.as_bool().unwrap_or(true);
            }
            if key == "privacy.clipboardKeep" {
                state.clipboard_set_limit(value.as_u64().unwrap_or(crate::clipboard::MAX_ENTRIES as u64) as usize);
            }
            let (k, s) = state.keyboard_setting(key, value);
            keyboard |= k;
            shortcuts |= s;
        };
        match v.get("event").and_then(Value::as_str) {
            Some("settings") => {
                if let Some(vals) = v["values"].as_object() {
                    for (key, value) in vals {
                        take(self, key, value);
                    }
                }
            }
            Some("setting") => {
                if let Some(key) = v["key"].as_str() {
                    take(self, key, &v["value"]);
                }
            }
            _ => {}
        }
        if displays {
            self.apply_displays();
        }
        if keyboard {
            self.apply_keyboard();
        }
        if shortcuts {
            self.apply_shortcuts();
        }
        if idle {
            self.arm_idle();
        }
        if layout {
            self.apply_layout_settings();
        }
    }

    fn set_display_setting(&mut self, key: &str, value: &Value) -> bool {
        match key {
            "displays" => match serde_json::from_value::<Displays>(value.clone()) {
                Ok(d) if d != self.displays => {
                    self.displays = d;
                    true
                }
                Ok(_) => false,
                Err(e) => {
                    tracing::warn!(%e, "ignoring unreadable display settings");
                    false
                }
            },
            "displays.test" => {
                let t = parse_trial(value);
                if t != self.display_trial {
                    self.display_trial = t;
                    true
                } else {
                    false
                }
            }
            _ => false,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn trials_parse_and_null_means_none() {
        let t = parse_trial(
            &serde_json::json!({"config": {"monitor": [{"id": "builtin", "scale": 1.5}]}, "until": 1794240000000u64}),
        )
        .unwrap();
        assert_eq!((t.config.monitor[0].scale, t.until), (1.5, 1794240000000));
        assert_eq!(parse_trial(&Value::Null), None);
        assert_eq!(parse_trial(&serde_json::json!({"until": 5})), None);
    }
}
