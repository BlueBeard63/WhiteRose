//! Touchpad gestures, driven as the backends drive them (swipe begin,
//! updates, end): three-finger swipes switch workspace following the
//! fingers, a bound gesture runs its shortcut when the fingers lift,
//! three fingers drag a window when that's on, and what isn't bound
//! stays the app's.

mod common;

use common::{tiles::*, *};
use serde_json::json;
use smithay::utils::{Logical, Point};
use std::time::Instant;
use wayland_client::{delegate_noop, globals::registry_queue_init, Connection, Dispatch, QueueHandle};
use wayland_protocols::wp::pointer_gestures::zv1::client::{
    zwp_pointer_gesture_pinch_v1::{Event as PinchEvent, ZwpPointerGesturePinchV1},
    zwp_pointer_gesture_swipe_v1::{Event as SwipeEvent, ZwpPointerGestureSwipeV1},
    zwp_pointer_gestures_v1::ZwpPointerGesturesV1,
};
use whiterose_wm::{gestures::Live, WhiteRose};

delegate_noop!(App: ignore ZwpPointerGesturesV1);

impl Dispatch<ZwpPointerGesturePinchV1, ()> for App {
    fn event(
        app: &mut Self,
        _: &ZwpPointerGesturePinchV1,
        event: PinchEvent,
        _: &(),
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        app.pinch_events.push(event);
    }
}

impl Dispatch<ZwpPointerGestureSwipeV1, ()> for App {
    fn event(
        app: &mut Self,
        _: &ZwpPointerGestureSwipeV1,
        event: SwipeEvent,
        _: &(),
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        app.swipe_events.push(event);
    }
}

fn listen(c: &mut Client, conn: &Connection) -> (ZwpPointerGesturePinchV1, ZwpPointerGestureSwipeV1) {
    let (globals, _) = registry_queue_init::<App>(conn).unwrap();
    let qh = c.queue.handle();
    let manager: ZwpPointerGesturesV1 = globals.bind(&qh, 1..=3, ()).unwrap();
    let pointer = c.seat.get_pointer(&qh, ());
    let pinch = manager.get_pinch_gesture(&pointer, &qh, ());
    let swipe = manager.get_swipe_gesture(&pointer, &qh, ());
    c.queue.roundtrip(&mut c.app).unwrap();
    (pinch, swipe)
}

fn point_at_app(s: &mut WhiteRose) {
    let w = s.focused_window().unwrap();
    let at = s.space.element_location(&w).unwrap();
    s.on_pointer_motion((at + Point::from((100, 100))).to_f64(), 0);
}

fn swipe(s: &mut WhiteRose, fingers: u32, steps: &[(f64, f64)]) {
    s.swipe_begin(fingers, 0);
    for (i, (dx, dy)) in steps.iter().enumerate() {
        s.swipe_update(i as u32 + 1, Point::<f64, Logical>::from((*dx, *dy)));
    }
}

#[test]
fn three_fingers_switch_workspace_and_spring() {
    let mut h = Headless::new(true);
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        c.open_bar();
        ask.run(|s| {
            // Left 200 of the 300 a workspace takes: two thirds of the way
            // to workspace 2, drawn so before the fingers lift.
            swipe(s, 3, &[(-20.0, 0.0), (-80.0, 0.0), (-100.0, 0.0)]);
            assert!(matches!(s.gesture, Live::Workspace { .. }));
            let slide = *s.workspace_sliding(Instant::now()).expect("following the fingers");
            assert_eq!((slide.from, slide.to), (0, 1));
            assert!((slide.along.get(Instant::now()) - 2.0 / 3.0).abs() < 1e-6);
            assert_eq!(s.workspaces.active(), 0, "not switched until they lift");
            s.swipe_end(10, false);
            assert_eq!(s.workspaces.active(), 1);
            let slide = *s.workspace_sliding(Instant::now()).expect("springing on");
            assert_eq!(slide.along.target(), 1.0);
            assert!(s.animating());

            // A little way and back the other way: stays, springing back.
            swipe(s, 3, &[(20.0, 0.0), (30.0, 0.0)]);
            let slide = *s.workspace_sliding(Instant::now()).unwrap();
            assert_eq!((slide.from, slide.to), (1, 0), "right brings in the one before");
            std::thread::sleep(std::time::Duration::from_millis(100)); // no flick
            s.swipe_end(20, false);
            assert_eq!(s.workspaces.active(), 1);
            assert_eq!(s.workspace_sliding(Instant::now()).unwrap().along.target(), 0.0);

            // Cancelled half way: back.
            swipe(s, 3, &[(-200.0, 0.0)]);
            s.swipe_end(30, true);
            assert_eq!(s.workspaces.active(), 1);

            // Nothing before the first workspace.
            s.switch_workspace(0);
            swipe(s, 3, &[(50.0, 0.0), (100.0, 0.0)]);
            assert!(matches!(s.gesture, Live::Workspace { .. }));
            s.swipe_end(40, false);
            assert_eq!(s.workspaces.active(), 0);
        });
    });
}

#[test]
fn unbound_gestures_stay_the_apps() {
    let mut h = Headless::new(true);
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        c.open_bar();
        ask.run(|s| {
            swipe(s, 4, &[(-200.0, 0.0)]);
            assert!(matches!(s.gesture, Live::Passing), "four fingers go straight to the app");
            s.swipe_end(5, false);
            s.pinch_begin(2, 0);
            assert!(matches!(s.gesture, Live::Passing), "so does pinch to zoom");
            s.pinch_end(1, false);
            // Three fingers pinching out: held until it's clear, then handed on.
            s.pinch_begin(3, 0);
            s.pinch_update(1, Point::from((0.0, 0.0)), 1.05, 0.0);
            assert!(matches!(s.gesture, Live::Pinch { .. }));
            s.pinch_update(2, Point::from((0.0, 0.0)), 1.2, 0.0);
            assert!(matches!(s.gesture, Live::Passing));
            s.pinch_end(3, false);
            assert_eq!(s.workspaces.active(), 0);
        });
    });
}

#[test]
fn a_bound_gesture_runs_its_shortcut_when_the_fingers_lift() {
    let mut h = Headless::new(true);
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        c.open_bar();
        let (a, _ta) = open(&mut c);
        c.attach_buffer(&a, 400, 300);
        c.queue.roundtrip(&mut c.app).unwrap();
        ask.run(|s| {
            s.gestures_setting("gestures.bindings", &json!({"3-swipe-up": "fullscreen", "4-pinch-in": "nope"}));
            let w = s.focused_window().expect("focused");
            swipe(s, 3, &[(0.0, -30.0), (0.0, -30.0)]);
            assert!(!s.fullscreen.contains(&w), "not yet");
            s.swipe_end(5, false);
            assert!(s.fullscreen.contains(&w));
            // Not a shortcut that exists: the app's.
            s.pinch_begin(4, 0);
            s.pinch_update(1, Point::from((0.0, 0.0)), 0.7, 0.0);
            assert!(matches!(s.gesture, Live::Passing));
            s.pinch_end(2, false);
            // The setting replaced the defaults: left or right is the app's now.
            swipe(s, 3, &[(-200.0, 0.0)]);
            assert!(matches!(s.gesture, Live::Passing));
            s.swipe_end(6, false);
        });
    });
}

#[test]
fn three_fingers_drag_a_window_when_that_is_on() {
    let mut h = Headless::new(true);
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        c.open_bar();
        let (a, _ta) = open(&mut c);
        c.attach_buffer(&a, 400, 300);
        c.queue.roundtrip(&mut c.app).unwrap();
        ask.run(|s| {
            s.gestures_setting("gestures.dragWindow", &json!(true));
            let w = s.space.elements().next().cloned().unwrap();
            let at = s.space.element_location(&w).unwrap();
            let middle = (at + Point::from((200, 150))).to_f64();
            s.on_pointer_motion(middle, 0);
            swipe(s, 3, &[(30.0, 10.0), (20.0, 10.0)]);
            assert!(matches!(s.gesture, Live::Drag));
            assert_eq!(s.space.element_location(&w).unwrap(), at + Point::from((50, 20)));
            s.swipe_end(5, false);
            assert!(!s.seat.get_pointer().unwrap().is_grabbed(), "let go");
            // Swipes take four fingers now.
            swipe(s, 4, &[(-200.0, 0.0)]);
            assert!(matches!(s.gesture, Live::Workspace { .. }));
            s.swipe_end(6, false);
            assert_eq!(s.workspaces.active(), 1);
            // Three fingers on no window: the app's (nothing to drag).
            s.on_pointer_motion(Point::from((1400.0, 850.0)), 7);
            swipe(s, 3, &[(-200.0, 0.0)]);
            assert!(matches!(s.gesture, Live::Passing));
            s.swipe_end(8, false);
        });
    });
}

#[test]
fn two_finger_pinch_reaches_the_client_immediately_even_with_desktop_bindings() {
    let mut h = Headless::new(true);
    h.state
        .gestures_setting("gestures.bindings", &json!({"2-pinch-in": "close-window", "2-pinch-out": "overview-open"}));
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let (_pinch, _swipe) = listen(&mut c, &conn);
        let (surface, _t) = open_with(&mut c, |t| t.set_app_id("FigCraft".into()));
        c.attach_buffer(&surface, 400, 300);
        ask.run(|s| {
            point_at_app(s);
            s.pinch_begin(2, 10);
            assert!(matches!(s.gesture, Live::Passing));
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert!(matches!(&c.app.pinch_events[..],
            [PinchEvent::Begin { time: 10, fingers: 2, surface: target, .. }] if *target == surface));

        ask.run(|s| s.pinch_update(11, Point::from((2.0, -3.0)), 1.01, 0.5));
        c.queue.roundtrip(&mut c.app).unwrap();
        assert!(
            matches!(c.app.pinch_events.last(),
            Some(PinchEvent::Update { time: 11, dx, dy, scale, rotation })
                if *dx == 2.0 && *dy == -3.0 && (*scale - 1.01).abs() < 1.0 / 256.0 && *rotation == 0.5),
            "a tiny update must arrive before the fingers lift: {:?}",
            c.app.pinch_events
        );

        ask.run(|s| {
            // Reversing direction and changing settings must not steal it.
            s.gestures_setting("gestures.bindings", &json!({"2-pinch-in": "overview-open"}));
            s.pinch_update(12, Point::from((-1.0, 2.0)), 0.7, -0.5);
            s.pinch_end(13, true);
            assert!(!s.overview_active());
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert_eq!(c.app.pinch_events.len(), 4);
        assert!(matches!(c.app.pinch_events.last(), Some(PinchEvent::End { time: 13, cancelled: 1, .. })));
        assert_eq!(c.app.toplevel_closes, 0, "the desktop must not run close-window");
    });
}

#[test]
fn an_open_apps_rule_bypasses_desktop_swipes_pinches_and_window_drag() {
    let mut h = Headless::new(true);
    h.state.gestures_setting("gestures.dragWindow", &json!(true));
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let (_pinch, _swipe) = listen(&mut c, &conn);
        let (surface, _t) = open_with(&mut c, |t| t.set_app_id("FigCraft".into()));
        c.attach_buffer(&surface, 400, 300);
        let before = ask.run(|s| {
            point_at_app(s);
            // Added after the app opened: no restart needed.
            s.rules_setting("windows.rules", &json!([{"app": "^FigCraft$", "gesturesToApp": true}]));
            let at = s.space.element_location(&s.focused_window().unwrap()).unwrap();
            s.swipe_begin(3, 10);
            s.swipe_update(11, Point::from((-1.0, 0.0)));
            assert!(matches!(s.gesture, Live::Passing));
            (at.x, at.y)
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert!(matches!(&c.app.swipe_events[..],
            [SwipeEvent::Begin { fingers: 3, .. }, SwipeEvent::Update { time: 11, dx, .. }] if *dx == -1.0));
        ask.run(move |s| {
            s.rules_setting("windows.rules", &json!([]));
            s.swipe_update(12, Point::from((-200.0, 0.0)));
            s.swipe_end(13, false);
            assert_eq!(s.workspaces.active(), 0);
            let at = s.space.element_location(&s.focused_window().unwrap()).unwrap();
            assert_eq!((at.x, at.y), before, "removing the rule cannot turn this swipe into a window drag");
            s.rules_setting("windows.rules", &json!([{"app": "^FigCraft$", "gesturesToApp": true}]));
            s.pinch_begin(3, 20);
            s.pinch_update(21, Point::from((0.0, 0.0)), 0.99, 0.0);
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert!(matches!(
            &c.app.pinch_events[..],
            [PinchEvent::Begin { fingers: 3, .. }, PinchEvent::Update { time: 21, .. }]
        ));
        assert!(matches!(c.app.swipe_events.last(), Some(SwipeEvent::End { cancelled: 0, .. })));
        ask.run(|s| {
            s.pinch_end(22, false);
            // A later, more specific rule restores desktop controls.
            s.rules_setting(
                "windows.rules",
                &json!([
                    {"app": ".*", "gesturesToApp": true},
                    {"app": "^FigCraft$", "gesturesToApp": false}
                ]),
            );
            s.swipe_begin(3, 30);
            assert!(matches!(s.gesture, Live::Drag));
            s.swipe_end(31, true);
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert_eq!(c.app.swipe_events.len(), 4, "desktop drag sends no gesture to the app");
    });
}

#[test]
fn desktop_bindings_are_snapshotted_before_direction_is_known() {
    let mut h = Headless::new(true);
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let (_pinch, _swipe) = listen(&mut c, &conn);
        let (surface, _t) = open(&mut c);
        c.attach_buffer(&surface, 400, 300);
        ask.run(|s| {
            point_at_app(s);
            s.gestures_setting("gestures.bindings", &json!({"3-swipe-up": "close-window"}));
            s.swipe_begin(3, 10);
            s.gestures_setting("gestures.bindings", &json!({"3-swipe-down": "close-window"}));
            s.swipe_update(11, Point::from((0.0, 20.0)));
            s.swipe_end(12, false);
            s.gestures_setting("gestures.bindings", &json!({"3-pinch-in": "close-window"}));
            s.pinch_begin(3, 20);
            s.gestures_setting("gestures.bindings", &json!({"3-pinch-out": "close-window"}));
            s.pinch_update(21, Point::from((0.0, 0.0)), 1.2, 0.0);
            s.pinch_end(22, false);
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert_eq!(c.app.toplevel_closes, 0);
        assert!(matches!(
            &c.app.swipe_events[..],
            [SwipeEvent::Begin { time: 10, .. }, SwipeEvent::Update { time: 11, .. }, SwipeEvent::End { time: 12, .. }]
        ));
        assert!(matches!(
            &c.app.pinch_events[..],
            [PinchEvent::Begin { time: 20, .. }, PinchEvent::Update { time: 21, .. }, PinchEvent::End { time: 22, .. }]
        ));
    });
}

#[test]
fn buffered_gestures_are_not_replayed_into_a_new_pointer_target() {
    let mut h = Headless::new(true);
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let (_pinch, _swipe) = listen(&mut c, &conn);
        let (surface, _t) = open_with(&mut c, |t| t.set_app_id("first".into()));
        c.attach_buffer(&surface, 400, 300);
        let (other, _other_t) = open_with(&mut c, |t| t.set_app_id("second".into()));
        c.attach_buffer(&other, 400, 300);
        ask.run(|s| {
            let windows = all(s);
            s.space.map_element(windows[0].clone(), (50, 100), false);
            s.space.map_element(windows[1].clone(), (700, 100), false);
            s.on_pointer_motion(Point::from((100.0, 150.0)), 0);
            s.pinch_begin(3, 10);
            // Leave while direction is unknown, and end without another update.
            s.on_pointer_motion(Point::from((750.0, 150.0)), 11);
            s.pinch_end(12, false);
            s.on_pointer_motion(Point::from((100.0, 150.0)), 13);
            s.swipe_begin(3, 20);
            s.on_pointer_motion(Point::from((750.0, 150.0)), 21);
            s.swipe_update(22, Point::from((0.0, 20.0)));
            s.swipe_end(23, false);
            assert!(!s.overview_active());
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert!(c.app.pinch_events.is_empty());
        assert!(c.app.swipe_events.is_empty());
    });
}

#[test]
fn gesture_rules_follow_the_pointer_not_keyboard_focus() {
    let mut h = Headless::new(true);
    h.state.rules_setting("windows.rules", &json!([{"app": "^FigCraft$", "gesturesToApp": true}]));
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let (_pinch, _swipe) = listen(&mut c, &conn);
        let (canvas, _canvas_t) = open_with(&mut c, |t| t.set_app_id("FigCraft".into()));
        c.attach_buffer(&canvas, 400, 300);
        let (other, _other_t) = open_with(&mut c, |t| t.set_app_id("other".into()));
        c.attach_buffer(&other, 400, 300);
        ask.run(|s| {
            let windows = all(s);
            s.space.map_element(windows[0].clone(), (50, 100), false);
            s.space.map_element(windows[1].clone(), (700, 100), false);
            s.focus_window(Some(windows[1].clone()));
            s.on_pointer_motion(Point::from((100.0, 150.0)), 0);
            s.swipe_begin(3, 10);
            s.swipe_update(11, Point::from((-200.0, 0.0)));
            s.swipe_end(12, false);
            assert_eq!(s.workspaces.active(), 0);
            // Conversely, keyboard focus on the canvas must not exempt other windows.
            s.focus_window(Some(windows[0].clone()));
            s.on_pointer_motion(Point::from((750.0, 150.0)), 13);
            s.swipe_begin(3, 20);
            s.swipe_update(21, Point::from((-200.0, 0.0)));
            s.swipe_end(22, false);
            assert_eq!(s.workspaces.active(), 1);
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert!(matches!(&c.app.swipe_events[..],
            [SwipeEvent::Begin { surface, .. }, SwipeEvent::Update { .. }, SwipeEvent::End { .. }] if *surface == canvas));
    });
}

#[test]
fn subscribed_apps_do_not_implicitly_take_desktop_gestures() {
    let mut h = Headless::new(true);
    h.state.gestures_setting(
        "gestures.bindings",
        &json!({"3-swipe-horizontal": "workspaces", "3-pinch-in": "fullscreen", "2-pinch-in": "fullscreen"}),
    );
    h.drive(|conn, ask| {
        let mut c = Client::connect(&conn);
        let (_pinch, _swipe) = listen(&mut c, &conn);
        let (surface, _t) = open(&mut c);
        c.attach_buffer(&surface, 400, 300);
        ask.run(|s| {
            point_at_app(s);
            let w = s.focused_window().unwrap();
            s.pinch_begin(3, 10);
            s.pinch_update(11, Point::from((0.0, 0.0)), 0.7, 0.0);
            assert!(!s.fullscreen.contains(&w), "shortcuts wait for lift");
            s.pinch_end(12, false);
            assert!(s.fullscreen.contains(&w));
            s.unfullscreen(&w);
            // A saved two-finger binding is still usable outside app windows.
            s.on_pointer_motion(Point::from((1400.0, 700.0)), 20);
            s.pinch_begin(2, 21);
            s.pinch_update(22, Point::from((0.0, 0.0)), 0.7, 0.0);
            s.pinch_end(23, false);
            assert!(s.fullscreen.contains(&w));
            s.unfullscreen(&w);
            point_at_app(s);
            swipe(s, 3, &[(-200.0, 0.0)]);
            s.swipe_end(30, false);
            assert_eq!(s.workspaces.active(), 1);
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert!(c.app.pinch_events.is_empty(), "subscriptions aren't ownership requests");
        assert!(c.app.swipe_events.is_empty());
    });
}
