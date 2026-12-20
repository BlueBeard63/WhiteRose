//! Maximize and fullscreen, driven by a real client (title-bar buttons send
//! these requests) and by the SUPER+F shortcut.

mod common;

use common::tiles::{all, open_with, rect, set, told_tiled, AREA};
use common::*;
use serde_json::json;
use smithay::{reexports::wayland_protocols::xdg::shell::server::xdg_toplevel::State as ServerState, utils::Point};
use std::{
    io::{BufRead, BufReader, Write},
    os::unix::net::UnixStream,
    sync::{Arc, Mutex},
    time::Duration,
};
use wayland_client::{globals::registry_queue_init, Connection, Dispatch, QueueHandle};
use wayland_protocols::xdg::foreign::zv2::client::{zxdg_exported_v2, zxdg_exporter_v2};
use whiterose_wm::keybind::Action;
use whiterose_wm::win::WinExt;

#[test]
fn tile_wins_over_restored_fullscreen_and_maximized_until_the_first_buffer() {
    let mut h = Headless::new(true);
    set(&mut h.state, "windows.layout", json!("dwindle"));
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        c.open_bar();
        let (win, toplevel) = open_with(&mut c, |t| {
            t.set_app_id("code".into());
            t.set_maximized();
            t.set_fullscreen(None);
        });
        let first = c.app.toplevel_configures[0].clone();
        assert_eq!((first.0, first.1), (AREA.2, AREA.3));
        assert!(!first.2.contains(&MAXIMIZED) && !first.2.contains(&FULLSCREEN));
        // Some apps restore their state after the first configure, but
        // before they've presented a window the user can interact with.
        let seen = c.app.toplevel_configures.len();
        toplevel.set_fullscreen(None);
        assert!(!c.next_toplevel_configure(seen).2.contains(&FULLSCREEN));
        c.attach_buffer(&win, AREA.2, AREA.3);
        let seen = c.app.toplevel_configures.len();
        toplevel.set_fullscreen(None);
        assert!(c.next_toplevel_configure(seen).2.contains(&FULLSCREEN));
        toplevel.unset_fullscreen();
        c.queue.roundtrip(&mut c.app).unwrap();
        ask.run(|s| {
            let w = &all(s)[0];
            assert!(told_tiled(w));
            assert_eq!(rect(s, w), Some(AREA));
        });
    });
}

#[test]
fn startup_rules_can_force_normal_or_honor_the_app() {
    for (layout, startup, fullscreen) in
        [("floating", None, true), ("floating", Some("normal"), false), ("dwindle", Some("app"), true)]
    {
        let mut h = Headless::new(true);
        set(&mut h.state, "windows.layout", json!(layout));
        h.state.rules_setting("windows.rules", &json!([{"app":"code","startup":startup}]));
        h.run(
            |conn| {
                let mut c = Client::connect(&conn);
                open_with(&mut c, |t| {
                    t.set_app_id("code".into());
                    t.set_fullscreen(None);
                });
                c.app.toplevel_configures[0].2.clone()
            },
            |s, states| {
                assert_eq!(states.contains(&FULLSCREEN), fullscreen, "{layout}: {startup:?}");
                assert_eq!(s.fullscreen.contains(&all(s)[0]), fullscreen);
            },
        );
    }
}

#[test]
fn native_dialog_keeps_parent_fullscreen_on_the_other_monitor_and_returns_focus() {
    let mut h = Headless::new(true);
    let second = h.add_output("TEST-2", (W, 0));
    set(&mut h.state, "windows.layout", json!("dwindle"));
    h.drive(move |conn, ask| {
        let mut c = Client::connect(&conn);
        let (parent, main) = c.open_window();
        c.attach_buffer(&parent, W, H);
        ask.run(move |s| s.fullscreen_to(&all(s)[0], Some(second)));
        c.queue.roundtrip(&mut c.app).unwrap();
        let (child, dialog) = open_with(&mut c, |t| t.set_parent(Some(&main)));
        c.attach_buffer(&child, 500, 400);
        ask.run(|s| {
            let windows = all(s);
            let (p, d) = (&windows[0], &windows[1]);
            assert!(p.has(ServerState::Fullscreen));
            assert!(!s.is_tiled(d));
            assert_eq!(s.place_of(d).unwrap().loc, (W + (W - 500) / 2, (H - 400) / 2).into());
            let at = (W as f64 * 1.5, H as f64 / 2.0).into();
            assert_eq!(s.surface_under(at).map(|(surface, _)| surface), d.surface());
            assert_eq!(s.keyboard_focus(), d.surface());
        });
        dialog.destroy();
        child.destroy();
        c.queue.roundtrip(&mut c.app).unwrap();
        ask.run(|s| {
            let p = &all(s)[0];
            assert_eq!(s.keyboard_focus(), p.surface());
            assert!(p.has(ServerState::Fullscreen));
        });
    });
}

#[test]
fn an_unparented_picker_floats_without_floating_ordinary_files() {
    let mut h = Headless::new(true);
    set(&mut h.state, "windows.layout", json!("dwindle"));
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            c.open_bar();
            open_with(&mut c, |t| t.set_app_id("whiterose-files".into()));
            let (picker, _) = open_with(&mut c, |t| t.set_app_id("whiterose-files-picker".into()));
            c.attach_buffer(&picker, 1040, 680);
        },
        |s, ()| {
            let ws = all(s);
            assert!(s.is_tiled(&ws[0]));
            assert!(!s.is_tiled(&ws[1]));
            assert_eq!(s.place_of(&ws[1]).unwrap().loc, ((W - 1040) / 2, (H + BAR as i32 - 680) / 2).into());
        },
    );
}

wayland_client::delegate_noop!(App: ignore zxdg_exporter_v2::ZxdgExporterV2);

impl Dispatch<zxdg_exported_v2::ZxdgExportedV2, Arc<Mutex<String>>> for App {
    fn event(
        _: &mut Self,
        _: &zxdg_exported_v2::ZxdgExportedV2,
        event: zxdg_exported_v2::Event,
        value: &Arc<Mutex<String>>,
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        if let zxdg_exported_v2::Event::Handle { handle } = event {
            *value.lock().unwrap() = handle;
        }
    }
}

#[test]
fn portal_picker_uses_the_exported_parent_instead_of_the_pointer_output() {
    let mut h = Headless::new(true);
    let socket = h.state.ipc.as_ref().unwrap().path.clone();
    let second = h.add_output("TEST-2", (W, 0));
    second.change_current_state(None, None, Some(smithay::output::Scale::Fractional(1.25)), None);
    let logical = (W * 4 / 5, H * 4 / 5);
    let size = (1040.min(logical.0 - 32), 680.min(logical.1 - 32));
    set(&mut h.state, "windows.layout", json!("dwindle"));
    h.drive(move |conn, ask| {
        let mut c = Client::connect(&conn);
        let (parent, _) = c.open_window();
        c.attach_buffer(&parent, W, H);
        ask.run(move |s| s.fullscreen_to(&all(s)[0], Some(second)));
        c.queue.roundtrip(&mut c.app).unwrap();

        let (globals, mut queue) = registry_queue_init::<App>(&conn).unwrap();
        let qh = queue.handle();
        let exporter: zxdg_exporter_v2::ZxdgExporterV2 = globals.bind(&qh, 1..=1, ()).unwrap();
        let handle = Arc::new(Mutex::new(String::new()));
        let _exported = exporter.export_toplevel(&parent, &qh, handle.clone());
        queue.roundtrip(&mut c.app).unwrap();
        let handle = handle.lock().unwrap().clone();
        assert!(!handle.is_empty());
        let mut stream = UnixStream::connect(socket).unwrap();
        stream.set_read_timeout(Some(Duration::from_secs(2))).unwrap();
        writeln!(stream, "{}", json!({"cmd": "file_picker", "parent": format!("wayland:{handle}")})).unwrap();
        let mut ready = BufReader::new(&stream);
        let mut line = String::new();
        loop {
            assert_ne!(ready.read_line(&mut line).unwrap(), 0);
            if line.trim() == r#"{"event":"file_picker_ready"}"# {
                break;
            }
            line.clear();
        }
        let (picker, _) = open_with(&mut c, |t| t.set_app_id("whiterose-files-picker".into()));
        c.attach_buffer(&picker, size.0, size.1);
        ask.run(move |s| {
            let windows = all(s);
            assert!(windows[0].has(ServerState::Fullscreen));
            assert_eq!(
                rect(s, &windows[1]),
                Some((W + (logical.0 - size.0) / 2, (logical.1 - size.1) / 2, size.0, size.1)),
                "picker stays inside the usable area of the scaled monitor"
            );
            assert_eq!(
                s.surface_under((W as f64 + logical.0 as f64 / 2.0, logical.1 as f64 / 2.0).into())
                    .map(|(surface, _)| surface),
                windows[1].surface()
            );
        });
    });
}

#[test]
fn maximize_fills_the_area_below_the_bar_and_restores() {
    let mut h = Headless::new(true);
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            let _bar = c.open_bar();
            let (_surface, toplevel) = c.open_window();

            let seen = c.app.toplevel_configures.len();
            toplevel.set_maximized();
            let maximized = c.next_toplevel_configure(seen);

            toplevel.unset_maximized();
            let restored = c.next_toplevel_configure(seen + 1);
            (maximized, restored)
        },
        |_, ((w, h, states), (_, _, restored_states))| {
            assert_eq!((w, h), (W, H - BAR as i32), "maximized size should be the screen minus the bar");
            assert!(states.contains(&MAXIMIZED), "states: {states:?}");
            assert!(!restored_states.contains(&MAXIMIZED), "still maximized after unset: {restored_states:?}");
        },
    );
}

#[test]
fn bar_gets_clicks_on_its_strip_normally() {
    // Control for the fullscreen test below: without fullscreen, the bar wins.
    let mut h = Headless::new(true);
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            let (bar, _layer) = c.open_bar();
            c.attach_buffer(&bar, W, BAR as i32);
            let (win, _t) = c.open_window();
            c.attach_buffer(&win, 400, 300);
        },
        |state, ()| {
            let (surface, _) = state.surface_under(Point::from((300.0, 10.0))).expect("bar is under the pointer");
            let output = state.space.outputs().next().unwrap().clone();
            let map = smithay::desktop::layer_map_for_output(&output);
            let bar = map.layers().find(|l| l.namespace() == "whiterose-bar").unwrap();
            assert_eq!(&surface, bar.wl_surface());
        },
    );
}

#[test]
fn fullscreen_covers_the_bar_and_takes_the_pointer() {
    let mut h = Headless::new(true);
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            let (bar, _layer) = c.open_bar();
            c.attach_buffer(&bar, W, BAR as i32);
            let (surface, toplevel) = c.open_window();
            let seen = c.app.toplevel_configures.len();
            toplevel.set_fullscreen(None);
            let configure = c.next_toplevel_configure(seen);
            // Draw at the size we were given, as a real app would.
            c.attach_buffer(&surface, configure.0, configure.1);
            configure
        },
        |state, (w, h, states)| {
            assert_eq!((w, h), (W, H), "fullscreen size should be the whole output");
            assert!(states.contains(&FULLSCREEN), "states: {states:?}");

            let out = state.space.outputs().next().unwrap().clone();
            let fs = state.fullscreen_on(&out).cloned().expect("compositor tracks the fullscreen window");
            assert_eq!(state.space.element_location(&fs), Some(Point::from((0, 0))));
            // A point inside the bar's strip now belongs to the window, not the bar.
            let bar_strip = Point::from((300.0, 10.0));
            let (surface, _) = state.surface_under(bar_strip).expect("something under the pointer");
            assert_eq!(&surface, fs.toplevel().unwrap().wl_surface(), "the bar should be covered");
        },
    );
}

#[test]
fn super_f_toggles_fullscreen_on_the_focused_window() {
    let mut h = Headless::new(true);
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            c.open_window();
        },
        |state, ()| {
            let out = state.space.outputs().next().unwrap().clone();
            let w = state.focused_window().expect("new window is focused");
            let fullscreen = |w: &smithay::desktop::Window| {
                w.toplevel().unwrap().with_pending_state(|s| s.states.contains(ServerState::Fullscreen))
            };

            state.run_action(Action::ToggleFullscreen);
            assert!(fullscreen(&w));
            assert_eq!(state.fullscreen_on(&out), Some(&w));

            state.run_action(Action::ToggleFullscreen);
            assert!(!fullscreen(&w));
            assert_eq!(state.fullscreen_on(&out), None);
        },
    );
}

#[test]
fn opening_a_window_leaves_fullscreen() {
    let mut h = Headless::new(true);
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            let (_s, first) = c.open_window();
            let seen = c.app.toplevel_configures.len();
            first.set_fullscreen(None);
            c.next_toplevel_configure(seen);
            // A second window, e.g. a dialog: it must not end up hidden behind fullscreen.
            c.app.toplevel_configured = false;
            c.open_window();
            c.queue.roundtrip(&mut c.app).unwrap();
        },
        |state, ()| {
            let out = state.space.outputs().next().unwrap().clone();
            assert_eq!(state.fullscreen_on(&out), None, "fullscreen should end when a new window opens");
            assert_eq!(state.space.elements().count(), 2);
        },
    );
}

#[test]
fn closing_a_fullscreen_window_clears_fullscreen() {
    let mut h = Headless::new(true);
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            let (surface, toplevel) = c.open_window();
            let seen = c.app.toplevel_configures.len();
            toplevel.set_fullscreen(None);
            c.next_toplevel_configure(seen);
            toplevel.destroy();
            surface.destroy();
            c.queue.roundtrip(&mut c.app).unwrap();
        },
        |state, ()| {
            assert!(state.fullscreen.is_empty(), "stale fullscreen reference kept");
            assert!(state.filling.is_empty(), "stale output kept");
            assert!(state.restore_geometry.is_empty(), "stale restore geometry kept");
        },
    );
}

/// A window on the second monitor (to the right of the first).
fn on_second_output(state: &mut whiterose_wm::WhiteRose) -> smithay::desktop::Window {
    let w = state.space.elements().next().unwrap().clone();
    state.space.map_element(w.clone(), (W + 100, 200), false);
    w
}

#[test]
fn fullscreen_fills_the_monitor_the_window_is_on() {
    let mut h = Headless::new(true);
    let second = h.add_output("TEST-2", (W, 0));
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            let (surface, _t) = c.open_window();
            c.attach_buffer(&surface, 400, 300);
        },
        |state, ()| {
            on_second_output(state);
        },
    );
    let w = h.state.space.elements().next().unwrap().clone();
    h.state.fullscreen(&w);
    let first = h.output.clone().unwrap();
    assert_eq!(h.state.space.element_location(&w), Some(Point::from((W, 0))), "fills the second monitor");
    assert_eq!(h.state.fullscreen_on(&second), Some(&w));
    assert_eq!(h.state.fullscreen_on(&first), None, "the first monitor carries on as it was");
    // Windows and the bar on the first monitor still take the pointer.
    assert!(h.state.output_at(Point::from((10.0, 10.0))).as_ref() == Some(&first));

    // Back: where it was, on the second monitor.
    h.state.unfullscreen(&w);
    assert_eq!(h.state.space.element_location(&w), Some(Point::from((W + 100, 200))));
    assert!(h.state.filling.is_empty());
}

#[test]
fn fullscreen_goes_to_the_monitor_asked_for_and_follows_it() {
    let mut h = Headless::new(true);
    let second = h.add_output("TEST-2", (W, 0));
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            let (surface, _t) = c.open_window();
            c.attach_buffer(&surface, 400, 300);
        },
        |_, ()| {},
    );
    let w = h.state.space.elements().next().unwrap().clone();
    h.state.fullscreen_to(&w, Some(second.clone()));
    assert_eq!(h.state.space.element_location(&w), Some(Point::from((W, 0))));

    // The second monitor is moved to the left of the first: the window goes with it.
    h.state.space.map_output(&second, (-W, 0));
    h.state.refit_windows();
    assert_eq!(h.state.space.element_location(&w), Some(Point::from((-W, 0))));
    assert_eq!(h.state.fullscreen_on(&second), Some(&w));
}

#[test]
fn maximize_fills_the_monitor_the_window_is_on() {
    let mut h = Headless::new(true);
    let second = h.add_output("TEST-2", (W, 0));
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            let (surface, _t) = c.open_window();
            c.attach_buffer(&surface, 400, 300);
        },
        |state, ()| {
            on_second_output(state);
        },
    );
    let w = h.state.space.elements().next().unwrap().clone();
    h.state.maximize(&w);
    assert_eq!(h.state.output_of(&w), Some(second));
    assert_eq!(h.state.space.element_location(&w), Some(Point::from((W, 0))));
    h.state.unmaximize(&w);
    assert_eq!(h.state.space.element_location(&w), Some(Point::from((W + 100, 200))));
}

#[test]
fn minimize_hides_until_focused_again() {
    let mut h = Headless::new(true);
    h.run(
        |conn| {
            let mut c = Client::connect(&conn);
            let (a, _ta) = c.open_window();
            c.attach_buffer(&a, 400, 300);
            let (b, tb) = c.open_window();
            c.attach_buffer(&b, 400, 300);
            // The title bar's minimise button on the newest window.
            tb.set_minimized();
            c.queue.roundtrip(&mut c.app).unwrap();
        },
        |state, ()| {
            let all: Vec<_> = state.workspaces.mru().to_vec();
            assert_eq!(all.len(), 2);
            let hidden = state.minimized.first().cloned().expect("a window is minimised");
            assert_eq!(state.space.elements().count(), 1, "it's gone from the screen");
            let other = all.iter().find(|w| **w != hidden).unwrap().clone();
            assert_eq!(state.focused_window(), Some(other.clone()), "focus moves to the other window");

            // Away and back: it stays minimised.
            state.switch_workspace(1);
            state.switch_workspace(0);
            assert_eq!(state.space.elements().count(), 1, "switching workspaces doesn't bring it back");

            // Clicking it in the dock or ALT+TAB focuses it: it's back.
            state.activate_window(&hidden);
            assert!(state.minimized.is_empty());
            assert_eq!(state.space.elements().count(), 2);
            assert_eq!(state.focused_window(), Some(hidden));
        },
    );
}
