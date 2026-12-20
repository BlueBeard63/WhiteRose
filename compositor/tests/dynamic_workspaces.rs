//! Dynamic numbering is a pager change, not a move between workspace slots.

mod common;

use std::{
    io::{BufRead, BufReader, Write},
    os::unix::net::UnixStream,
    time::Duration,
};

use common::{tiles::*, *};
use serde_json::json;
use whiterose_wm::{
    ipc::Event,
    keybind::Action,
    layout::{snap::picker_layouts, Dir, Layout},
    outputs, WhiteRose,
};

fn enable(s: &mut WhiteRose) {
    s.daemon_message(&json!({"event":"setting","key":"windows.workspaces.dynamic","value":true}));
    s.after_dispatch();
}

fn slots(s: &WhiteRose) -> Vec<u8> {
    match s.workspaces_event() {
        Event::Workspaces { slots, .. } => slots,
        _ => unreachable!(),
    }
}

#[test]
fn closing_a_workspace_keeps_the_later_layout_and_its_tiles() {
    let mut h = Headless::new(true);
    enable(&mut h.state);
    set(&mut h.state, "windows.layout.workspaces", json!({"3":"master"}));
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        c.open_bar();
        let _first = open(&mut c);
        ask.run(|s| s.switch_workspace(1));
        let (middle, tm) = open(&mut c);
        ask.run(|s| s.switch_workspace(2));
        let _later = open(&mut c);
        let _second_tile = open(&mut c);
        let old = ask.run(|s| {
            assert_eq!(slots(s), [1, 2, 3, 4]);
            let ws = all(s);
            assert_eq!(s.tile_set_of(&ws[2]).unwrap().tiling.layout(), Layout::Master);
            (rect(s, &ws[2]), rect(s, &ws[3]))
        });
        tm.destroy();
        middle.destroy();
        c.queue.roundtrip(&mut c.app).unwrap();
        ask.run(move |s| {
            assert_eq!(slots(s), [1, 3, 4]);
            assert_eq!(s.workspaces.active(), 1);
            assert_eq!(s.workspaces.active_slot(), 2);
            let ws = all(s);
            assert_eq!(s.tile_set_of(&ws[1]).unwrap().workspace, 2);
            assert_eq!((rect(s, &ws[1]), rect(s, &ws[2])), old);
            assert_eq!(s.focused_window().as_ref(), Some(&ws[2]));
            assert_eq!(s.tiling.settings.workspaces.get(&2), Some(&Layout::Master));
        });
    });
}

#[test]
fn a_shifted_floating_workspace_uses_its_own_snap_zones() {
    let mut h = Headless::new(true);
    enable(&mut h.state);
    let output = outputs::info(h.output.as_ref().unwrap()).id;
    set(&mut h.state, "windows.snap.zones.workspaces", json!({"2":{output:[[0,0,1,1]]}}));
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let (first, t) = open(&mut c);
        ask.run(|s| s.switch_workspace(1));
        let _other = open(&mut c);
        t.destroy();
        first.destroy();
        c.queue.roundtrip(&mut c.app).unwrap();
        ask.run(|s| {
            assert_eq!(s.workspaces.active(), 0);
            assert_eq!(s.workspaces.active_slot(), 1);
            s.snap_picker(false);
            let id = outputs::info(s.space.outputs().next().unwrap()).id;
            let grid = s.tiling.settings.zones_for(1, &id).unwrap();
            assert_eq!(s.snap.picker.as_ref().unwrap().layouts, picker_layouts(Some(grid)));
        });
    });
}

#[test]
fn closing_the_active_workspace_refocuses_the_nearest_and_minimized_windows_count() {
    let mut h = Headless::new(true);
    enable(&mut h.state);
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let _first = open(&mut c);
        ask.run(|s| {
            let w = all(s)[0].clone();
            s.minimize(&w);
        });
        ask.run(|s| {
            assert_eq!(slots(s), [1, 2], "a minimized app still occupies its workspace");
            assert_eq!(s.workspaces.active(), 0);
            s.switch_workspace(1);
        });
        let _second = open(&mut c);
        ask.run(|s| s.switch_workspace(2));
        let (third, t) = open(&mut c);
        c.attach_buffer(&third, 400, 300);
        ask.run(|s| assert_eq!(slots(s), [1, 2, 3, 4]));
        t.destroy();
        third.destroy();
        c.queue.roundtrip(&mut c.app).unwrap();
        ask.run(|s| {
            assert_eq!(s.workspaces.active(), 1);
            assert_eq!(s.focused_window().as_ref(), all(s).get(1));
            assert_eq!(s.workspaces.count(), 3);
        });
    });
}

#[test]
fn move_and_follow_keeps_the_destination_while_dropping_the_source() {
    let mut h = Headless::new(true);
    enable(&mut h.state);
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let _main = open(&mut c);
        ask.run(|s| s.run_action(Action::MoveToWorkspaceStep(Dir::Right)));
        ask.run(|s| {
            let w = &all(s)[0];
            assert_eq!(s.workspaces.active(), 0, "destination now has number 1");
            assert_eq!(s.workspaces.active_slot(), 1);
            assert_eq!(s.focused_window().as_ref(), Some(w));
            assert!(s.space.element_location(w).is_some());
        });
    });
}

#[test]
fn hidden_tabs_follow_their_workspace_when_it_renumbers() {
    let mut h = Headless::new(true);
    enable(&mut h.state);
    set(&mut h.state, "windows.layout.workspaces", json!({"2":"dwindle"}));
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let (first, t) = open(&mut c);
        ask.run(|s| s.run_action(Action::Workspace(2)));
        let _a = open(&mut c);
        let _b = open(&mut c);
        ask.run(|s| {
            s.toggle_group();
            assert_eq!(s.tiling.strips[0].tabs.len(), 2);
        });
        t.destroy();
        first.destroy();
        c.queue.roundtrip(&mut c.app).unwrap();
        ask.run(|s| {
            assert_eq!(slots(s), [2, 3]);
            let windows = all(s);
            assert_eq!(windows.len(), 2);
            assert!(windows.iter().all(|w| s.workspaces.workspace_of(w) == Some(0)));
            let hidden = windows.iter().find(|w| s.tiling.groups.is_hidden(w)).unwrap();
            assert!(s.space.element_location(hidden).is_none());
            s.next_tab(true);
            assert_eq!(s.focused_window().as_ref(), Some(hidden));
        });
    });
}

#[test]
fn numbered_rules_use_an_existing_workspace_or_fall_back_to_current() {
    let mut h = Headless::new(true);
    enable(&mut h.state);
    h.state.rules_setting("windows.rules", &json!([{"app":"missing","workspace":9}, {"app":"spare","workspace":2}]));
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let _first = open(&mut c);
        ask.run(|s| assert_eq!(slots(s), [1, 2]));
        let _missing = open_with(&mut c, |t| t.set_app_id("missing".into()));
        let _spare = open_with(&mut c, |t| t.set_app_id("spare".into()));
        ask.run(|s| {
            let windows = all(s);
            assert_eq!(slots(s), [1, 2, 3]);
            assert_eq!(s.workspaces.active(), 0);
            assert_eq!(s.workspaces.workspace_of(&windows[1]), Some(0));
            assert_eq!(s.workspaces.workspace_of(&windows[2]), Some(1));
            assert!(s.space.element_location(&windows[2]).is_none());
        });
    });
}

#[test]
fn a_strip_drop_is_rejected_if_the_destination_has_renumbered() {
    let mut h = Headless::new(true);
    enable(&mut h.state);
    let path = h.state.ipc.as_ref().unwrap().path.clone();
    h.drive(move |conn, ask| {
        let mut c = Client::connect(&conn);
        let (first, t) = open(&mut c);
        ask.run(|s| s.switch_workspace(1));
        let _second = open(&mut c);
        ask.run(|s| assert_eq!(slots(s), [1, 2, 3]));
        t.destroy();
        first.destroy();
        c.queue.roundtrip(&mut c.app).unwrap();
        let id = ask.run(|s| {
            assert_eq!(slots(s), [2, 3]);
            s.window_id(s.focused_window().as_ref().unwrap())
        });

        let mut wire = UnixStream::connect(path).unwrap();
        wire.set_read_timeout(Some(Duration::from_secs(3))).unwrap();
        let mut reader = BufReader::new(wire.try_clone().unwrap());
        let mut receive = || {
            let mut line = String::new();
            reader.read_line(&mut line).unwrap();
            serde_json::from_str::<serde_json::Value>(&line).unwrap()
        };
        while receive()["event"] != "activities" {}
        writeln!(wire, r#"{{"cmd":"move_window","id":{id},"n":2,"slot":2,"activity":"default"}}"#).unwrap();
        writeln!(wire, r#"{{"cmd":"workspace","n":2}}"#).unwrap();
        loop {
            let msg = receive();
            if msg["event"] == "workspaces" {
                assert_eq!(msg["active"], 2);
                assert_eq!(msg["occupied"], json!([1]));
                assert_eq!(msg["slots"], json!([2, 3]));
                break;
            }
        }
        writeln!(wire, r#"{{"cmd":"move_window","id":{id},"n":2,"slot":3,"activity":"default"}}"#).unwrap();
        loop {
            let msg = receive();
            if msg["event"] == "workspaces" {
                assert_eq!(msg["active"], 1);
                assert_eq!(msg["occupied"], json!([1]));
                assert_eq!(msg["slots"], json!([3, 1]));
                break;
            }
        }
    });
}

#[test]
fn activities_compact_independently_even_when_one_is_hidden() {
    let mut h = Headless::new(true);
    enable(&mut h.state);
    h.state.daemon_message(&json!({"event":"settings","values":{
        "activities.enabled":true,
        "activities.list":[{"id":"default","name":"Main"},{"id":"work","name":"Work"}]
    }}));
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let (first, t) = open(&mut c);
        ask.run(|s| s.switch_workspace(1));
        let _second = open(&mut c);
        ask.run(|s| s.switch_activity("work"));
        let _work = open(&mut c);
        t.destroy();
        first.destroy();
        c.queue.roundtrip(&mut c.app).unwrap();
        ask.run(|s| {
            assert_eq!(slots(s), [1, 2]);
            let stash = s.activities.stashed.iter().find(|a| a.id == "default").unwrap();
            assert_eq!(stash.workspaces.slots(), [1, 2]);
            assert_eq!(stash.workspaces.active(), 0);
            s.switch_activity("default");
            assert_eq!(s.workspaces.active_slot(), 1);
            assert!(s.focused_window().is_some());
        });
    });
}
