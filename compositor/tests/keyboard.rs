//! Keyboard settings and shortcuts followed live from the settings
//! database, and shortcuts pausing while Settings records new keys.

mod common;

use common::*;
use smithay::{backend::input::KeyState, input::keyboard::Keycode};
use wayland_client::{
    protocol::wl_keyboard::{self, WlKeyboard},
    Connection, Dispatch, QueueHandle, WEnum,
};
use whiterose_wm::WhiteRose;

impl Dispatch<WlKeyboard, ()> for App {
    fn event(app: &mut Self, _: &WlKeyboard, event: wl_keyboard::Event, _: &(), _: &Connection, _: &QueueHandle<Self>) {
        match event {
            wl_keyboard::Event::Key { key, state, .. } => {
                app.keyboard_keys.push((key, state == WEnum::Value(wl_keyboard::KeyState::Pressed)));
            }
            wl_keyboard::Event::Modifiers { mods_depressed, .. } => app.keyboard_mods.push(mods_depressed),
            wl_keyboard::Event::Enter { keys, .. } => {
                app.keyboard_enter_keys = keys.as_chunks::<4>().0.iter().map(|k| u32::from_ne_bytes(*k)).collect();
            }
            _ => {}
        }
    }
}

#[test]
fn super_tap_forwards_release_before_focus_changes_and_typing_still_works() {
    let mut h = Headless::new(true);
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let _keyboard = c.seat.get_keyboard(&c.queue.handle(), ());
        c.open_window();
        c.queue.roundtrip(&mut c.app).unwrap();
        ask.run(|s| {
            key(s, SUPER, true);
            key(s, SUPER, false);
            assert!(!s.seat.get_keyboard().unwrap().modifier_state().logo);
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert!(c.app.keyboard_keys.ends_with(&[(125, true), (125, false)]), "{:?}", c.app.keyboard_keys);
        assert_eq!(c.app.keyboard_mods.last(), Some(&0), "SUPER released on the client too");
        // A later focus enter must not contain the released modifier.
        ask.run(|s| {
            let w = s.focused_window();
            s.focus_window(None);
            s.focus_window(w);
            key(s, 30 + 8, true);
            key(s, 30 + 8, false);
            chord(s, SUPER, KEY_2);
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert!(!c.app.keyboard_enter_keys.contains(&125));
        assert!(c.app.keyboard_keys.windows(2).any(|p| p == [(30, true), (30, false)]));
        ask.run(|s| assert_eq!(s.workspaces.active(), 1, "shortcuts still work after a tap"));
    });
}

#[test]
fn minimal_defaults_forward_optional_global_chords_to_clients() {
    let mut h = Headless::new(true);
    h.state.keyboard.overrides.clear();
    h.state.apply_shortcuts();
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let _keyboard = c.seat.get_keyboard(&c.queue.handle(), ());
        c.open_window();
        c.queue.roundtrip(&mut c.app).unwrap();
        for (modifier, code) in [(SUPER, 16), (SUPER, 28), (56 + 8, 15), (SUPER, 3)] {
            ask.run(move |state| chord(state, modifier, code + 8));
            c.queue.roundtrip(&mut c.app).unwrap();
            assert!(
                c.app.keyboard_keys.windows(2).any(|pair| pair == [(code, true), (code, false)]),
                "unassigned chord {modifier}/{code} did not reach the client: {:?}",
                c.app.keyboard_keys
            );
        }
        ask.run(|state| assert_eq!(state.workspaces.active(), 0, "unbound workspace keys stay in the app"));
    });
}

#[test]
fn super_in_an_open_overview_requests_search_instead_of_toggling_it_closed() {
    for style in ["gnome", "niri"] {
        for super_tap in [false, true] {
            let mut h = Headless::new(true);
            let s = &mut h.state;
            s.overview_setting("overview.style", &serde_json::json!(style));
            s.overview_setting("overview.superTap", &serde_json::json!(super_tap));
            s.open_overview();
            s.overview.open.jump(1.0);
            for _ in 0..2 {
                key(s, SUPER, true);
                key(s, SUPER, false);
                assert_eq!(s.overview.open.target(), 1.0, "{style}/{super_tap}: overview stays open");
                assert!(s.overview_view().unwrap().search.is_some(), "{style}/{super_tap}: search is offered");
                assert!(!s.seat.get_keyboard().unwrap().modifier_state().logo, "SUPER is released");
                let workspace = s.workspaces.active();
                for code in [108 + 8, 103 + 8, 28 + 8] {
                    key(s, code, true);
                    key(s, code, false);
                }
                assert_eq!(s.workspaces.active(), workspace, "search arrows must not switch workspaces");
                assert_eq!(s.overview.open.target(), 1.0, "search handles Enter, not niri workspace navigation");
            }
        }
    }
}

// evdev codes + 8.
const SUPER: u32 = 125 + 8;
const KEY_2: u32 = 3 + 8;
const KEY_3: u32 = 4 + 8;
const SPACE: u32 = 57 + 8;

fn key(state: &mut WhiteRose, code: u32, down: bool) {
    state.on_key(Keycode::new(code), if down { KeyState::Pressed } else { KeyState::Released }, 0);
}

fn chord(state: &mut WhiteRose, a: u32, b: u32) {
    key(state, a, true);
    key(state, b, true);
    key(state, b, false);
    key(state, a, false);
}

fn setting(state: &mut WhiteRose, k: &str, v: serde_json::Value) {
    let (kb, sc) = state.keyboard_setting(k, &v);
    if kb {
        state.apply_keyboard();
    }
    if sc {
        state.apply_shortcuts();
    }
}

#[test]
fn changed_shortcuts_take_effect_at_once() {
    let mut h = Headless::new(true);
    let s = &mut h.state;
    s.apply_shortcuts();
    chord(s, SUPER, KEY_2);
    assert_eq!(s.workspaces.active(), 1, "SUPER+2 is workspace 2 by default");

    // Workspaces move to CTRL+1-9 (with SUPER+3 as a plain key now).
    setting(s, "shortcuts.keys", serde_json::json!({"workspace": ["CTRL+1-9"]}));
    chord(s, SUPER, KEY_3);
    assert_eq!(s.workspaces.active(), 1, "the old keys no longer switch");
    chord(s, 29 + 8, KEY_3);
    assert_eq!(s.workspaces.active(), 2, "CTRL+3 is workspace 3");

    // Reset uses the new minimal defaults, not the legacy test configuration.
    setting(s, "shortcuts.keys", serde_json::json!({}));
    chord(s, SUPER, KEY_2);
    assert_eq!(s.workspaces.active(), 2, "optional workspace keys are now unassigned");
}

#[test]
fn shortcuts_pause_while_settings_records_keys() {
    let mut h = Headless::new(true);
    let s = &mut h.state;
    s.apply_shortcuts();
    s.shortcuts_paused = Some(7);
    chord(s, SUPER, KEY_3);
    assert_eq!(s.workspaces.active(), 0, "SUPER+3 reaches Settings instead");
    assert!(s.swallowed.is_empty(), "nothing swallowed, the app sees every key");
    s.shortcuts_paused = None;
    chord(s, SUPER, KEY_3);
    assert_eq!(s.workspaces.active(), 2);
}

#[test]
fn super_space_cycles_layouts_from_settings() {
    let mut h = Headless::new(true);
    let s = &mut h.state;
    s.apply_shortcuts();
    setting(s, "keyboard.layouts", serde_json::json!([{"layout": "gb"}, {"layout": "es"}]));
    let layout = |s: &mut WhiteRose| {
        let kb = s.seat.get_keyboard().unwrap();
        kb.with_xkb_state(s, |ctx| {
            let xkb = ctx.xkb().lock().unwrap();
            xkb.layout_name(xkb.active_layout()).to_string()
        })
    };
    assert_eq!(layout(s), "English (UK)");
    let names: Vec<_> = s.keyboard.view.iter().map(|l| l.name.as_str()).collect();
    assert_eq!(names, ["English (UK)", "Spanish"], "the shell is told their names");
    chord(s, SUPER, SPACE);
    assert_eq!(layout(s), "Spanish");
    assert_eq!(s.keyboard.active, 1, "and which is active");
    chord(s, SUPER, SPACE);
    assert_eq!(layout(s), "English (UK)");
}

// The pointer moves faster while Ctrl+Shift (mouse.fasterWith) and only
// those are held, mouse.fasterBy times; the keys still reach apps.
#[test]
fn ctrl_shift_held_moves_the_pointer_faster() {
    const CTRL: u32 = 29 + 8;
    const SHIFT: u32 = 42 + 8;
    let mut h = Headless::new(true);
    let s = &mut h.state;
    s.apply_shortcuts();
    let x = |s: &WhiteRose| s.seat.get_pointer().unwrap().current_location().x;
    s.on_pointer_motion((100.0, 100.0).into(), 0);

    s.on_pointer_relative((10.0, 0.0).into(), 1);
    assert_eq!(x(s), 110.0, "nothing held: its own speed");
    key(s, CTRL, true);
    s.on_pointer_relative((10.0, 0.0).into(), 2);
    assert_eq!(x(s), 120.0, "Ctrl alone isn't it");
    key(s, SHIFT, true);
    assert!(s.swallowed.is_empty(), "apps still get Ctrl and Shift");
    s.on_pointer_relative((10.0, 0.0).into(), 3);
    assert_eq!(x(s), 150.0, "3× while Ctrl+Shift is held");
    s.pointer_setting("mouse.fasterBy", &serde_json::json!(2));
    s.on_pointer_relative((10.0, 0.0).into(), 4);
    assert_eq!(x(s), 170.0, "2× once set so");
    key(s, SUPER, true);
    s.on_pointer_relative((10.0, 0.0).into(), 5);
    assert_eq!(x(s), 180.0, "with SUPER too, it's another combination");
    key(s, SUPER, false);
    key(s, SHIFT, false);
    key(s, CTRL, false);
    s.on_pointer_relative((10.0, 0.0).into(), 6);
    assert_eq!(x(s), 190.0, "let go: its own speed");

    s.pointer_setting("mouse.fasterWith", &serde_json::json!(""));
    key(s, CTRL, true);
    key(s, SHIFT, true);
    s.on_pointer_relative((10.0, 0.0).into(), 7);
    assert_eq!(x(s), 200.0, "off");
}
