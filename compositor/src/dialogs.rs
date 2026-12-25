//! Floating toplevel dialogs and the desktop portal's Files picker.

use std::cell::Cell;

use smithay::{
    desktop::Window,
    output::Output,
    utils::{Logical, Point, Rectangle, Size},
    xwayland::xwm::WmWindowType,
};

use crate::{win::WinExt, WhiteRose};

struct Dialog {
    parent: Option<u64>,
    output: Output,
    positioned: Cell<bool>,
}

impl WhiteRose {
    fn known_windows(&self) -> impl Iterator<Item = &Window> {
        self.space.elements().chain(self.hidden_at.iter().map(|(w, _)| w))
    }

    fn dialog_window(&self, id: u64) -> Option<&Window> {
        if id == 0 {
            return None;
        }
        self.known_windows().find(|w| self.window_id(w) == id)
    }

    fn x11_parent(&self, id: u32) -> Option<&Window> {
        self.known_windows().find(|w| self.window_id(w) != 0 && w.x11_surface().is_some_and(|x| x.window_id() == id))
    }

    pub(crate) fn portal_parent(&self, handle: &str) -> Option<Window> {
        if handle.len() > 256 {
            return None;
        }
        if let Some(handle) = handle.strip_prefix("wayland:") {
            let surface = self.xdg_foreign_state.exported_surface(handle)?;
            return self.window_for_surface(&surface);
        }
        let id = handle.strip_prefix("x11:")?;
        let id = u32::from_str_radix(id.strip_prefix("0x").unwrap_or(id), 16).ok()?;
        self.x11_parent(id).cloned()
    }

    pub(crate) fn is_dialog(w: &Window) -> bool {
        w.user_data().get::<Dialog>().is_some()
    }

    /// Treat xdg parented toplevels and X11 transients as dialogs. The
    /// separately identified WhiteRose picker floats even without a parent.
    pub(crate) fn prepare_dialog(&mut self, w: &Window) -> bool {
        let picker = w.ids().0.as_deref() == Some("whiterose-files-picker");
        let x11 = w.x11_surface();
        let x11_parent = x11.and_then(|x| x.is_transient_for());
        let x11_dialog = x11.is_some_and(|x| x.window_type() == Some(WmWindowType::Dialog));
        let xdg_parent = w.toplevel().and_then(|t| t.parent());
        if !picker && !x11_dialog && x11_parent.is_none() && xdg_parent.is_none() {
            return false;
        }
        let registered_parent = picker
            .then(|| w.pid(&self.display_handle))
            .flatten()
            .and_then(|pid| self.take_picker_parent(pid))
            .and_then(|id| self.dialog_window(id).cloned());
        let parent = registered_parent
            .or_else(|| xdg_parent.and_then(|s| self.window_for_surface(&s)))
            .or_else(|| x11_parent.and_then(|id| self.x11_parent(id).cloned()))
            .filter(|p| p != w);
        let output = parent
            .as_ref()
            .and_then(|p| {
                if self.space.element_location(p).is_some() {
                    return self.output_of(p);
                }
                self.place_of(p)
                    .and_then(|r| self.output_at((r.loc + Point::from((r.size.w / 2, r.size.h / 2))).to_f64()))
                    .or_else(|| self.output_of(p))
            })
            .or_else(|| self.pointer_output())
            .or_else(|| self.output_of(w));
        let Some(output) = output else { return false };
        let parent = parent.or_else(|| self.fullscreen_on(&output).cloned());
        w.user_data().insert_if_missing(|| Dialog {
            parent: parent.as_ref().map(|p| self.window_id(p)),
            output: output.clone(),
            positioned: Cell::new(false),
        });

        let area = self.usable_area_on(&output);
        let bounds = ((area.size.w - 32).max(1), (area.size.h - 32).max(1)).into();
        if let Some(t) = w.toplevel() {
            t.with_pending_state(|s| s.bounds = Some(bounds));
        }
        let chosen = if picker {
            let size = (1040.min(bounds.w), 680.min(bounds.h)).into();
            w.pend(|s| s.size = Some(size));
            size
        } else {
            w.geometry().size
        };
        let parent_rect = parent.as_ref().and_then(|p| self.place_of(p));
        self.space.map_element(w.clone(), centered(area, parent_rect, chosen), false);

        if let Some(parent) = parent {
            let stash = self
                .activities
                .stashed
                .iter()
                .find_map(|s| s.workspaces.workspace_of(&parent).map(|ws| (s.id.clone(), ws)));
            let ws = stash.as_ref().map(|(_, ws)| *ws).or_else(|| self.workspaces.workspace_of(&parent));
            let hidden = ws.is_some_and(|ws| self.workspaces.move_to(w, ws));
            if let Some((activity, _)) = stash {
                self.set_window_activity(w, Some(&activity));
            } else if hidden {
                self.hide(w);
                w.set_activated(false);
                self.focus_window(self.next_focus());
            }
        }
        if self.space.element_location(w).is_some() {
            // Preserve the requesting app's fullscreen state. If a
            // different app covers it, reveal the dialog as an ordinary
            // window opening on that output would.
            if let Some(fs) = self.fullscreen_on(&output).filter(|fs| !self.dialog_of(w, fs)).cloned() {
                self.unfullscreen(&fs);
            }
        }
        true
    }

    /// Use the real window geometry (including client-side decorations) on
    /// its first drawn frame, once the size chosen by the client is known.
    pub(crate) fn place_dialog(&mut self, w: &Window) {
        let Some(dialog) = w.user_data().get::<Dialog>() else { return };
        let size = w.geometry().size;
        if size.w <= 0 || size.h <= 0 || dialog.positioned.get() {
            return;
        }
        let Some(o) =
            self.space.output_geometry(&dialog.output).map(|_| dialog.output.clone()).or_else(|| self.output_of(w))
        else {
            return;
        };
        dialog.positioned.set(true);
        let parent = dialog.parent.and_then(|id| self.dialog_window(id)).and_then(|p| self.place_of(p));
        let at = centered(self.usable_area_on(&o), parent, size);
        if self.space.element_location(w).is_some() {
            self.space.map_element(w.clone(), at, false);
        } else if let Some((_, loc)) = self.hidden_at.iter_mut().find(|(hidden, _)| hidden == w) {
            *loc = at;
        }
    }

    pub(crate) fn dialog_focus_return(&self, w: &Window) -> Option<Window> {
        let surface = w.surface()?;
        if self.keyboard_focus().as_ref() != Some(&surface) {
            return None;
        }
        let id = w.user_data().get::<Dialog>()?.parent?;
        self.space.elements().find(|p| self.window_id(p) == id).cloned()
    }

    /// Follow the parent chain for nested prompts without letting an
    /// unrelated floating window cover a fullscreen application.
    pub(crate) fn dialog_of(&self, w: &Window, ancestor: &Window) -> bool {
        let mut current = w;
        for _ in 0..16 {
            let Some(parent) = current.user_data().get::<Dialog>().and_then(|d| d.parent) else { return false };
            if parent == self.window_id(ancestor) {
                return true;
            }
            let Some(window) = self.dialog_window(parent) else { return false };
            current = window;
        }
        false
    }
}

fn centered(
    area: Rectangle<i32, Logical>,
    parent: Option<Rectangle<i32, Logical>>,
    size: Size<i32, Logical>,
) -> Point<i32, Logical> {
    let center = parent.and_then(|p| area.intersection(p)).unwrap_or(area);
    Point::from((
        (center.loc.x + (center.size.w - size.w) / 2).clamp(area.loc.x, area.loc.x + (area.size.w - size.w).max(0)),
        (center.loc.y + (center.size.h - size.h) / 2).clamp(area.loc.y, area.loc.y + (area.size.h - size.h).max(0)),
    ))
}
