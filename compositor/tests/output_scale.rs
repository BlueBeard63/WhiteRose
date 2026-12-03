//! Each window has one stable preferred output, not whichever monitor last
//! completed a frame. Exercise the actual fractional-scale protocol.
mod common;

use common::*;
use smithay::output::Scale;
use wayland_client::{delegate_noop, globals::registry_queue_init, Connection, Dispatch, QueueHandle};
use wayland_protocols::wp::fractional_scale::v1::client::{
    wp_fractional_scale_manager_v1::WpFractionalScaleManagerV1,
    wp_fractional_scale_v1::{self, WpFractionalScaleV1},
};
use whiterose_wm::render;

delegate_noop!(App: ignore WpFractionalScaleManagerV1);
impl Dispatch<WpFractionalScaleV1, ()> for App {
    fn event(
        app: &mut Self,
        _: &WpFractionalScaleV1,
        event: wp_fractional_scale_v1::Event,
        _: &(),
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        if let wp_fractional_scale_v1::Event::PreferredScale { scale } = event {
            app.preferred_scales.push(scale);
        }
    }
}

#[test]
fn other_monitors_do_not_change_a_windows_preferred_scale() {
    let mut h = Headless::new(true);
    let first = h.output.clone().unwrap();
    let second = h.add_output("TEST-2", (W, 0));
    second.change_current_state(None, None, Some(Scale::Fractional(1.5)), None);
    h.drive(move |conn, ask| {
        let mut c = Client::connect(&conn);
        let (globals, _) = registry_queue_init::<App>(&conn).unwrap();
        let manager: WpFractionalScaleManagerV1 = globals.bind(&c.queue.handle(), 1..=1, ()).unwrap();
        let (surface, _) = c.open_window();
        let _scale = manager.get_fractional_scale(&surface, &c.queue.handle(), ());
        c.attach_buffer(&surface, 400, 300);
        ask.run(move |s| {
            for _ in 0..4 {
                render::send_frame_callbacks(&first, s);
                render::send_frame_callbacks(&second, s);
            }
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert!(!c.app.preferred_scales.is_empty());
        assert!(c.app.preferred_scales.iter().all(|s| *s == 120), "{:?}", c.app.preferred_scales);

        ask.run(|s| s.run_action(whiterose_wm::keybind::Action::MoveToOutput(whiterose_wm::layout::Dir::Right)));
        ask.run(|s| {
            let outputs: Vec<_> = s.space.outputs().cloned().collect();
            for o in outputs {
                render::send_frame_callbacks(&o, s);
            }
        });
        c.queue.roundtrip(&mut c.app).unwrap();
        assert_eq!(c.app.preferred_scales.last(), Some(&180), "changes once when moved to the other monitor");
    });
}
