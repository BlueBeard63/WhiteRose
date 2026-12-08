//! Input handling: shortcuts first, then forwarding to clients.
//! Pointer handling follows Smithay's smallvil example (MIT).

use crate::win::WinExt;
use smithay::{
    backend::input::{
        AbsolutePositionEvent, Axis, AxisSource, ButtonState, Event, GestureBeginEvent as _, GestureEndEvent as _,
        GesturePinchUpdateEvent as _, GestureSwipeUpdateEvent as _, InputBackend, InputEvent, KeyState,
        KeyboardKeyEvent, PointerAxisEvent, PointerButtonEvent, PointerMotionEvent,
    },
    desktop::Window,
    input::{
        keyboard::FilterResult,
        pointer::{AxisFrame, ButtonEvent, GestureHoldEndEvent, GrabStartData, MotionEvent},
    },
    utils::{Logical, Point, Serial, SERIAL_COUNTER},
};

use crate::{
    grabs::tile_grab::nearest_corner,
    keybind::{is_logo_key, Action, Mods},
    state::WhiteRose,
};

impl WhiteRose {
    pub fn process_input_event<I: InputBackend>(&mut self, event: InputEvent<I>) {
        match event {
            InputEvent::Keyboard { event, .. } => {
                self.on_key(event.key_code(), event.state(), Event::time_msec(&event))
            }
            InputEvent::PointerMotionAbsolute { event, .. } => {
                let Some(output) = self.space.outputs().next() else { return };
                let Some(output_geo) = self.space.output_geometry(output) else { return };
                let pos = event.position_transformed(output_geo.size) + output_geo.loc.to_f64();
                self.on_pointer_motion(pos, event.time_msec());
            }
            InputEvent::PointerMotion { event, .. } => self.on_pointer_relative(event.delta(), event.time_msec()),
            InputEvent::PointerButton { event, .. } => {
                self.on_pointer_button(event.button_code(), event.state(), event.time_msec())
            }
            InputEvent::PointerAxis { event, .. } => {
                self.activity();
                // Scrolling with SUPER held uses it: letting go mustn't open
                // the launcher.
                if self.super_held() {
                    self.logo_tap_pending = false;
                }
                let source = event.source();
                let amount =
                    |axis| event.amount(axis).unwrap_or_else(|| event.amount_v120(axis).unwrap_or(0.0) * 15.0 / 120.);
                // The niri-style overview scrolls along its workspaces.
                let at = self.seat.get_pointer().expect("seat has a pointer").current_location();
                if self.overview_active() && !self.is_locked() && self.top_layer_at(at).is_none() {
                    let finger = source == AxisSource::Finger;
                    if finger
                        && event.amount(Axis::Vertical) == Some(0.0)
                        && event.amount(Axis::Horizontal) == Some(0.0)
                    {
                        self.overview_scroll_stop();
                    } else if self.overview_scroll(amount(Axis::Vertical) + amount(Axis::Horizontal), finger) {
                        return;
                    }
                }
                let mut frame = AxisFrame::new(event.time_msec()).source(source);
                for axis in [Axis::Horizontal, Axis::Vertical] {
                    let v = amount(axis);
                    if v != 0.0 {
                        frame = frame.value(axis, v);
                        if let Some(discrete) = event.amount_v120(axis) {
                            frame = frame.v120(axis, discrete as i32);
                        }
                    }
                    if source == AxisSource::Finger && event.amount(axis) == Some(0.0) {
                        frame = frame.stop(axis);
                    }
                }
                let pointer = self.seat.get_pointer().expect("seat has a pointer");
                pointer.axis(self, frame);
                pointer.frame(self);
            }
            // Touchpad gestures: the desktop's if bound, else the app's
            // under the pointer (gestures.rs).
            InputEvent::GestureSwipeBegin { event, .. } => self.swipe_begin(event.fingers(), event.time_msec()),
            InputEvent::GestureSwipeUpdate { event, .. } => self.swipe_update(event.time_msec(), event.delta()),
            InputEvent::GestureSwipeEnd { event, .. } => self.swipe_end(event.time_msec(), event.cancelled()),
            InputEvent::GesturePinchBegin { event, .. } => self.pinch_begin(event.fingers(), event.time_msec()),
            InputEvent::GesturePinchUpdate { event, .. } => {
                self.pinch_update(event.time_msec(), event.delta(), event.scale(), event.rotation())
            }
            InputEvent::GesturePinchEnd { event, .. } => self.pinch_end(event.time_msec(), event.cancelled()),
            InputEvent::GestureHoldBegin { event, .. } => self.hold_begin(event.fingers(), event.time_msec()),
            InputEvent::GestureHoldEnd { event, .. } => {
                let e = GestureHoldEndEvent {
                    serial: SERIAL_COUNTER.next_serial(),
                    time: event.time_msec(),
                    cancelled: event.cancelled(),
                };
                self.with_pointer(|p, s| p.gesture_hold_end(s, &e));
            }
            _ => {}
        }
    }

    /// Runs `f` with the seat's pointer.
    pub(crate) fn with_pointer(&mut self, f: impl FnOnce(&smithay::input::pointer::PointerHandle<Self>, &mut Self)) {
        let pointer = self.seat.get_pointer().expect("seat has a pointer");
        f(&pointer, self);
    }

    /// A mouse or touchpad moved the pointer by `delta`: faster while the
    /// modifiers in `mouse.fasterWith` (and only those) are held. They still
    /// reach apps: nothing is taken. Also driven by tests.
    pub fn on_pointer_relative(&mut self, delta: Point<f64, Logical>, time: u32) {
        let pointer = self.seat.get_pointer().expect("seat has a pointer");
        let held = self.seat.get_keyboard().map(|k| Mods::from(&k.modifier_state()));
        let k = match (self.pointer.faster_with, held) {
            (Some(want), Some(held)) if held == want => self.pointer.faster_by,
            _ => 1.0,
        };
        let from = pointer.current_location();
        let pos = self.clamp_to_outputs(from, from + delta.upscale(k));
        self.on_pointer_motion(pos, time);
    }

    /// The pointer moved to `pos` (global coordinates). Also driven by tests.
    pub fn on_pointer_motion(&mut self, pos: Point<f64, Logical>, time: u32) {
        self.activity();
        let serial = SERIAL_COUNTER.next_serial();
        let pointer = self.seat.get_pointer().expect("seat has a pointer");
        let from = pointer.current_location();
        // The overview takes the pointer, except over the shell's layers
        // (the bar, its search).
        if self.overview_active()
            && !self.is_locked()
            && (self.overview.dragging.is_some() || self.top_layer_at(pos).is_none())
        {
            pointer.motion(self, None, &MotionEvent { location: pos, serial, time });
            pointer.frame(self);
            self.overview_pointer(pos);
            if self.draws_cursor {
                self.schedule_redraw();
            }
            return;
        }
        let under = self.surface_under(pos);
        let over_nothing = under.is_none();
        pointer.motion(self, under, &MotionEvent { location: pos, serial, time });
        pointer.frame(self);
        if !pointer.is_grabbed() {
            // Over nothing (a gap between windows): the arrow. Apps set
            // their cursor as the pointer enters them, but nothing does
            // here, so the last app's (a resize arrow at its edge) stayed.
            let arrow = smithay::input::pointer::CursorImageStatus::default_named();
            if over_nothing && self.cursor_status != arrow {
                self.cursor_status = arrow;
                self.schedule_redraw();
            }
            self.picker_pointer(pos);
            // (Dragging something is never a shake.)
            if self.draws_cursor {
                self.shake.motion(pos.x - from.x, pos.y - from.y, crate::shake::now_ms());
            }
        }
        // An X11 app dragging off its windows: catch it for Wayland ones.
        self.xdnd_pointer(pos);
        // The drag icon follows the pointer, and so does a pointer we draw.
        if self.dnd_icon.is_some() || self.draws_cursor {
            self.schedule_redraw();
        }
    }

    /// Where a relative move from `from` to `to` ends up: anywhere on a
    /// screen, else stopped at the edge of the screen it started on (so the
    /// pointer slides along edges and can't get lost in gaps between them).
    pub fn clamp_to_outputs(&self, from: Point<f64, Logical>, to: Point<f64, Logical>) -> Point<f64, Logical> {
        let geos: Vec<_> = self.space.outputs().filter_map(|o| self.space.output_geometry(o)).collect();
        if geos.iter().any(|g| g.to_f64().contains(to)) {
            return to;
        }
        let Some(g) = geos.iter().find(|g| g.to_f64().contains(from)).or(geos.first()) else { return to };
        let max = (g.loc + g.size).to_f64();
        Point::from((to.x.clamp(g.loc.x as f64, max.x - 1.0), to.y.clamp(g.loc.y as f64, max.y - 1.0)))
    }

    /// A pointer button changed (`button` is a Linux input code, e.g. 0x110
    /// for the left button). Also driven by tests.
    pub fn on_pointer_button(&mut self, button: u32, state: ButtonState, time: u32) {
        self.activity();
        self.logo_tap_pending = false;
        let pointer = self.seat.get_pointer().expect("seat has a pointer");
        let serial = SERIAL_COUNTER.next_serial();
        let button_state = state;
        if button_state == ButtonState::Pressed {
            self.shake.reset();
        }

        let at = pointer.current_location();
        if self.overview_active()
            && !self.is_locked()
            && (self.overview.pressed.is_some() || self.top_layer_at(at).is_none() || pointer.is_grabbed())
        {
            const BTN_LEFT: u32 = 0x110;
            if button == BTN_LEFT {
                self.overview_button(button_state == ButtonState::Pressed);
            }
            pointer.button(self, &ButtonEvent { button, state: button_state, serial, time });
            pointer.frame(self);
            return;
        }
        if button_state == ButtonState::Pressed && self.is_locked() {
            self.focus_lock_surface();
        } else if button_state == ButtonState::Pressed && !pointer.is_grabbed() {
            let at = pointer.current_location();
            if self.picker_click(at) {
                // The snap picker's: a cell was chosen (or a gap clicked).
            } else if let Some(layer) = self.top_layer_at(at) {
                // Clicks on panels never change window focus. Panels that
                // take typing (e.g. a search field) get the keyboard.
                if layer.can_receive_keyboard_focus() {
                    let keyboard = self.seat.get_keyboard().expect("seat has a keyboard");
                    keyboard.set_focus(self, Some(layer.wl_surface().clone()), serial);
                }
            } else {
                let clicked = self.window_under(at).map(|(w, _)| w.clone());
                // An X11 menu or tooltip takes the click, not the focus.
                if clicked.as_ref().is_some_and(crate::xwayland::unmanaged) {
                } else if !self.mouse_grab(button, at, clicked.as_ref(), serial) {
                    // Click-to-focus; clicking the background clears focus.
                    self.focus_window(clicked);
                }
            }
        }
        pointer.button(self, &ButtonEvent { button, state: button_state, serial, time });
        pointer.frame(self);
        // (Released: an X11 drag's drop catcher goes.)
        let at = pointer.current_location();
        self.xdnd_pointer(at);
    }

    /// SUPER+left-drag moves a window and SUPER+right-drag resizes it from
    /// the nearest corner; a tab shows its window (and drags it out);
    /// dragging the gap between tiles (or snapped windows) resizes them.
    /// True if a drag started (the click is the compositor's).
    fn mouse_grab(&mut self, button: u32, at: Point<f64, Logical>, clicked: Option<&Window>, serial: Serial) -> bool {
        const BTN_LEFT: u32 = 0x110;
        const BTN_RIGHT: u32 = 0x111;
        let start = GrabStartData { focus: None, button, location: at };
        if self.super_held() && (button == BTN_LEFT || button == BTN_RIGHT) {
            let Some(w) = clicked.filter(|w| !self.fullscreen.contains(w)).cloned() else { return false };
            self.focus_window(Some(w.clone()));
            if button == BTN_LEFT {
                self.start_move(w, start, serial);
            } else {
                let rect = self.space.element_geometry(&w).unwrap_or_default();
                self.start_resize(w, nearest_corner(rect, at), start, serial);
            }
            return true;
        }
        if button == BTN_LEFT && clicked.is_none() {
            // A tab: show it, and drag it if the pointer moves.
            if let Some(tab) = self.tab_at(at) {
                self.focus_window(Some(tab.clone()));
                self.start_move(tab, start, serial);
                return true;
            }
            if let Some((w, edges)) = self.gap_at(at) {
                self.start_tile_resize(&w, edges, start, serial);
                return true;
            }
            if let Some((w, edges)) = self.snap_gap_at(at) {
                self.start_snap_resize(&w, edges, start, serial);
                return true;
            }
        }
        false
    }

    /// Is SUPER held (or what stands in for it, with --mod ctrl-alt)?
    fn super_held(&self) -> bool {
        let Some(keyboard) = self.seat.get_keyboard() else { return false };
        let held = Mods::from(&keyboard.modifier_state());
        match self.keyboard.logo_remap {
            Some(m) => {
                (!m.ctrl || held.ctrl) && (!m.alt || held.alt) && (!m.shift || held.shift) && (!m.logo || held.logo)
            }
            None => held.logo,
        }
    }

    /// One key event from any backend (also driven directly by tests).
    pub fn on_key(&mut self, keycode: smithay::input::keyboard::Keycode, key_state: KeyState, time: u32) {
        self.activity();
        let serial = SERIAL_COUNTER.next_serial();
        let keyboard = self.seat.get_keyboard().expect("seat has a keyboard");
        let mut tap_action = None;

        let action =
            keyboard.input::<Option<Action>, _>(self, keycode, key_state, serial, time, |state, mods, handle| {
                // The unshifted symbol, so SUPER+SHIFT+1 is seen as "1", and
                // shortcuts keep working on non-Latin layouts.
                let sym = handle.raw_latin_sym_or_raw_current_sym().unwrap_or_else(|| handle.modified_sym());
                let pressed = key_state == KeyState::Pressed;

                // Ctrl+Alt+Fn (the keymap turns it into XF86Switch_VT_n):
                // always works, even locked, so you can get back to a console.
                use smithay::input::keyboard::keysyms::{KEY_XF86Switch_VT_1, KEY_XF86Switch_VT_12};
                let raw = handle.modified_sym().raw();
                if (KEY_XF86Switch_VT_1..=KEY_XF86Switch_VT_12).contains(&raw) && pressed && state.vt_switch.is_some() {
                    state.swallowed.push(keycode);
                    let vt = (raw - KEY_XF86Switch_VT_1 + 1) as i32;
                    return FilterResult::Intercept(Some(Action::SwitchVt(vt)));
                }

                // Locked: every key goes to the lock screen, no shortcuts.
                // Settings recording a new shortcut: it gets the keys.
                if state.is_locked() || state.shortcuts_paused.is_some() {
                    return FilterResult::Forward;
                }
                // While a switcher is open it owns the keyboard.
                if state.activities.picker.is_some() {
                    let text = handle.modified_sym().key_char();
                    return state.activity_picker_key(sym, text, pressed, Mods::from(mods), keycode);
                }
                if state.switcher.is_some() {
                    return state.switcher_key(sym, pressed, Mods::from(mods), keycode);
                }
                // The snap picker takes the arrows, Enter and Escape; its
                // own shortcut closes it.
                if pressed && state.snap.picker.is_some() {
                    let toggle =
                        matches!(state.bindings.lookup(Mods::from(mods), sym), Some(Action::SnapPicker(false)));
                    if toggle {
                        state.close_picker();
                    }
                    if toggle || state.picker_key(sym) {
                        state.swallowed.push(keycode);
                        return FilterResult::Intercept(None);
                    }
                }
                // Resize mode takes the arrows (and Escape or Enter ends it).
                if state.tiling.key_resize && pressed {
                    if let Some(result) = state.resize_mode_key(sym, keycode) {
                        return result;
                    }
                }

                // SUPER on its own opens the launcher, on release, and only if no
                // other key was pressed while it was held (or the overview, if
                // `overview.superTap` says so).
                if is_logo_key(sym) {
                    if pressed {
                        state.logo_tap_pending = !mods.ctrl && !mods.alt && !mods.shift;
                    } else if std::mem::take(&mut state.logo_tap_pending) {
                        if state.overview_active() {
                            // The visible overview owns search. Never open a
                            // second launcher above it, or toggle it closed.
                            tap_action = Some(Action::AppLauncher);
                        } else if state.overview_super_tap && state.overview_style != "off" {
                            tap_action = Some(Action::Overview(None));
                        } else {
                            tap_action = state.bindings.logo_tap().cloned();
                        }
                    }
                    // The press reached the client: its release and cleared
                    // modifiers must reach it too, BEFORE the launcher takes
                    // focus. Intercepting the release leaves SUPER stuck in
                    // clients (and in Smithay's forwarded pressed-key set).
                    return FilterResult::Forward;
                }

                // Esc closes the overview.
                if pressed && state.overview_active() && sym.raw() == smithay::input::keyboard::keysyms::KEY_Escape {
                    state.swallowed.push(keycode);
                    return FilterResult::Intercept(Some(Action::Overview(Some(false))));
                }
                // The niri-style overview: the arrows move along the
                // workspaces, Enter goes to the one in the middle.
                if pressed
                    && state.overview_active()
                    && state.overview_style == "niri"
                    && !state.overview.search_requested
                {
                    use smithay::input::keyboard::keysyms as k;
                    let step = |dir| state.overview_step_target(dir).map(|ws| Action::Workspace(ws as u8 + 1));
                    // (Past either end: nothing, but not the app's either.)
                    let action = match sym.raw() {
                        k::KEY_Left | k::KEY_Up => Some(step(-1)),
                        k::KEY_Right | k::KEY_Down => Some(step(1)),
                        k::KEY_Return | k::KEY_KP_Enter => Some(Some(Action::Overview(Some(false)))),
                        _ => None,
                    };
                    if let Some(action) = action {
                        state.swallowed.push(keycode);
                        return FilterResult::Intercept(action);
                    }
                }

                if pressed {
                    state.logo_tap_pending = false;
                    if let Some(action) = state.bindings.lookup(Mods::from(mods), sym).cloned() {
                        state.shortcut_mods = Mods::from(mods);
                        state.swallowed.push(keycode);
                        return FilterResult::Intercept(Some(action));
                    }
                } else if let Some(i) = state.swallowed.iter().position(|k| *k == keycode) {
                    // The client never saw the press, so it must not see the release.
                    state.swallowed.swap_remove(i);
                    return FilterResult::Intercept(None);
                }
                FilterResult::Forward
            });

        if let Some(action) = action.flatten().or(tap_action) {
            tracing::debug!(?action, "shortcut");
            self.run_action(action);
        }
        // SHIFT pressed or let go while dragging shows or hides the zones.
        self.snap_drag_refresh();
    }
}

impl WhiteRose {
    /// A key pressed in resize mode: an arrow resizes the focused window,
    /// Escape or Enter ends the mode, a modifier is passed on, and any other
    /// key ends it and then works as usual (None).
    fn resize_mode_key(
        &mut self,
        sym: smithay::input::keyboard::Keysym,
        keycode: smithay::input::keyboard::Keycode,
    ) -> Option<FilterResult<Option<Action>>> {
        use smithay::input::keyboard::keysyms as k;
        let dir = match sym.raw() {
            k::KEY_Left => Some(crate::layout::Dir::Left),
            k::KEY_Right => Some(crate::layout::Dir::Right),
            k::KEY_Up => Some(crate::layout::Dir::Up),
            k::KEY_Down => Some(crate::layout::Dir::Down),
            _ => None,
        };
        if let Some(d) = dir {
            self.swallowed.push(keycode);
            return Some(FilterResult::Intercept(Some(Action::ResizeDirection(d))));
        }
        if sym.is_modifier_key() {
            return Some(FilterResult::Forward);
        }
        self.tiling.key_resize = false;
        if matches!(sym.raw(), k::KEY_Escape | k::KEY_Return | k::KEY_KP_Enter) {
            self.swallowed.push(keycode);
            return Some(FilterResult::Intercept(None));
        }
        None
    }

    /// Keys while ALT+TAB / SUPER+TAB is open. Releasing the modifiers
    /// that opened it focuses the selection.
    /// A key while the activity picker is open: letting go of SUPER (if
    /// it was held to open it) or Enter goes there; SUPER+SHIFT+A, Tab or
    /// the arrows move; Esc closes it. Nothing reaches the app.
    fn activity_picker_key(
        &mut self,
        sym: smithay::input::keyboard::Keysym,
        text: Option<char>,
        pressed: bool,
        mods: Mods,
        keycode: smithay::input::keyboard::Keycode,
    ) -> smithay::input::keyboard::FilterResult<Option<Action>> {
        use smithay::input::keyboard::{keysyms as k, FilterResult};
        let Some((_, held)) = self.activities.picker else { return FilterResult::Forward };
        // Renaming an activity: the name field takes every key. Letting go of
        // SUPER doesn't switch while it's open, and no key reaches the app.
        if self.activities.rename.is_some() {
            if !pressed {
                if let Some(i) = self.swallowed.iter().position(|c| *c == keycode) {
                    self.swallowed.swap_remove(i);
                }
                return FilterResult::Forward;
            }
            match sym.raw() {
                k::KEY_Escape => self.cancel_activity_rename(),
                k::KEY_Return | k::KEY_KP_Enter => self.commit_activity_rename(),
                k::KEY_BackSpace => self.activity_rename_backspace(),
                _ => {
                    if let Some(c) = text {
                        self.activity_rename_char(c);
                    }
                }
            }
            self.swallowed.push(keycode);
            return FilterResult::Intercept(None);
        }
        if !pressed {
            if let Some(i) = self.swallowed.iter().position(|c| *c == keycode) {
                self.swallowed.swap_remove(i);
            }
            if held && !mods.logo {
                self.commit_activity_picker();
            }
            return FilterResult::Forward;
        }
        if is_logo_key(sym)
            || matches!(
                sym.raw(),
                k::KEY_Shift_L | k::KEY_Shift_R | k::KEY_Alt_L | k::KEY_Alt_R | k::KEY_Control_L | k::KEY_Control_R
            )
        {
            return FilterResult::Forward;
        }
        match sym.raw() {
            k::KEY_Tab | k::KEY_ISO_Left_Tab if mods.shift && !mods.logo => self.activity_picker_step(-1),
            k::KEY_Tab | k::KEY_ISO_Left_Tab | k::KEY_Right | k::KEY_Down | k::KEY_a | k::KEY_A => {
                self.activity_picker_step(1)
            }
            k::KEY_Left | k::KEY_Up => self.activity_picker_step(-1),
            k::KEY_Escape => {
                self.activities.picker = None;
                self.activities_sync();
            }
            k::KEY_Return | k::KEY_KP_Enter => self.commit_activity_picker(),
            _ => {}
        }
        self.logo_tap_pending = false;
        self.swallowed.push(keycode);
        FilterResult::Intercept(None)
    }

    fn switcher_key(
        &mut self,
        sym: smithay::input::keyboard::Keysym,
        pressed: bool,
        mods: Mods,
        keycode: smithay::input::keyboard::Keycode,
    ) -> smithay::input::keyboard::FilterResult<Option<Action>> {
        use smithay::input::keyboard::{keysyms as k, FilterResult};
        let Some((_, held)) = self.switcher.as_ref() else { return FilterResult::Forward };
        let held = *held;
        let raw = sym.raw();

        if !pressed {
            // Keep the swallowed-release bookkeeping straight.
            if let Some(i) = self.swallowed.iter().position(|c| *c == keycode) {
                self.swallowed.swap_remove(i);
            }
            let still_held = (!held.logo || mods.logo) && (!held.alt || mods.alt) && (!held.ctrl || mods.ctrl);
            if !still_held {
                self.commit_switcher();
            }
            // Modifier releases reach clients so their modifier state stays right.
            return FilterResult::Forward;
        }

        let is_modifier = matches!(
            raw,
            k::KEY_Alt_L
                | k::KEY_Alt_R
                | k::KEY_Super_L
                | k::KEY_Super_R
                | k::KEY_Control_L
                | k::KEY_Control_R
                | k::KEY_Shift_L
                | k::KEY_Shift_R
                | k::KEY_Meta_L
                | k::KEY_Meta_R
        );
        if is_modifier {
            return FilterResult::Forward;
        }

        let Some((s, _)) = self.switcher.as_mut() else { return FilterResult::Forward };
        match raw {
            k::KEY_Tab | k::KEY_ISO_Left_Tab if mods.shift => s.prev(),
            k::KEY_Tab | k::KEY_ISO_Left_Tab | k::KEY_Right | k::KEY_Down => s.next(),
            k::KEY_Left | k::KEY_Up => s.prev(),
            k::KEY_grave if s.mode == crate::switcher::Mode::Apps => s.next_window(),
            k::KEY_q => {
                let targets = s.close_targets();
                for w in self.workspaces.mru().iter().filter(|w| targets.contains(&self.window_id(w))) {
                    w.close();
                }
            }
            k::KEY_Escape => self.cancel_switcher(),
            k::KEY_Return | k::KEY_KP_Enter => self.commit_switcher(),
            _ => {}
        }
        self.switcher_sync();
        // No key typed while switching reaches the focused app.
        self.swallowed.push(keycode);
        FilterResult::Intercept(None)
    }
}
