//! Workspaces and focus history. Generic over the window type so the logic
//! is tested without a running compositor.

/// What the compositor must do to apply a workspace switch.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Switch<W> {
    pub hide: Vec<W>,
    /// Bottom-to-top stacking order.
    pub show: Vec<W>,
}

#[derive(Debug, Clone)]
pub struct Workspaces<W> {
    /// Stable slot, not the number displayed in the bar.
    active: usize,
    /// Per stable slot, windows in stacking order (last is on top).
    stacks: Vec<Vec<W>>,
    /// Displayed number -> stable slot. An unused slot remains available
    /// for a new workspace, and keeps its saved settings.
    order: Vec<usize>,
    spare: Option<usize>,
    dynamic: bool,
    dirty: bool,
    /// Every window, most recently focused first. Drives the switchers.
    mru: Vec<W>,
}

impl<W: Clone + PartialEq> Workspaces<W> {
    /// Creates `count` empty workspaces. Panics if `count` is 0.
    pub fn new(count: usize) -> Self {
        assert!(count > 0, "need at least one workspace");
        Workspaces {
            active: 0,
            stacks: vec![Vec::new(); count],
            order: (0..count).collect(),
            spare: None,
            dynamic: false,
            dirty: false,
            mru: Vec::new(),
        }
    }

    pub fn count(&self) -> usize {
        self.order.len()
    }

    /// Index (0-based) of the visible workspace.
    pub fn active(&self) -> usize {
        self.order.iter().position(|slot| *slot == self.active).expect("the active slot is visible")
    }

    pub fn active_slot(&self) -> usize {
        self.active
    }

    pub fn slot(&self, ws: usize) -> Option<usize> {
        self.order.get(ws).copied()
    }

    pub fn slots(&self) -> &[usize] {
        &self.order
    }

    pub fn needs_reconcile(&self, dynamic: bool) -> bool {
        self.dynamic != dynamic || dynamic && self.dirty
    }

    /// Rebuilds the displayed numbers after a batch of changes. Normally
    /// the active *slot* stays selected. If it emptied, select the closest
    /// occupied workspace, preferring the preceding one on a tie. A spare
    /// the user deliberately selected can stay empty without jumping away.
    pub fn reconcile(&mut self, dynamic: bool) -> bool {
        let mode_changed = self.dynamic != dynamic;
        if !self.needs_reconcile(dynamic) {
            return false;
        }
        self.dirty = false;
        self.dynamic = dynamic;
        if !dynamic {
            self.spare = None;
            self.order = (0..self.stacks.len()).collect();
            return true;
        }
        let old_slot = self.active;
        let old_active = self.active();
        let mut occupied: Vec<_> = self.order.iter().copied().filter(|&slot| !self.stacks[slot].is_empty()).collect();
        let active_empty = self.stacks[self.active].is_empty();
        let existing_spare = self.spare.filter(|&slot| self.stacks[slot].is_empty());
        let spare = if occupied.is_empty() && existing_spare.is_none() {
            Some(self.active)
        } else {
            existing_spare.or_else(|| self.stacks.iter().position(Vec::is_empty))
        };
        if active_empty && existing_spare != Some(self.active) {
            self.active = self
                .order
                .iter()
                .enumerate()
                .filter(|(_, slot)| !self.stacks[**slot].is_empty())
                .min_by_key(|(i, _)| (i.abs_diff(old_active), *i))
                .map(|(_, &slot)| slot)
                .or(spare)
                .expect("there is always a workspace to show");
        }
        occupied.extend(spare);
        self.spare = spare;
        let changed = mode_changed || occupied != self.order || old_slot != self.active;
        self.order = occupied;
        changed
    }

    pub fn windows(&self, ws: usize) -> &[W] {
        self.slot(ws).map(|slot| self.windows_in_slot(slot)).unwrap_or(&[])
    }

    pub(crate) fn windows_in_slot(&self, slot: usize) -> &[W] {
        &self.stacks[slot]
    }

    pub fn active_windows(&self) -> &[W] {
        &self.stacks[self.active]
    }

    pub fn workspace_of(&self, w: &W) -> Option<usize> {
        self.order.iter().position(|&slot| self.stacks[slot].contains(w))
    }

    /// Adds a new window on the active workspace, on top and focused.
    /// Adding a window that is already tracked just focuses it.
    pub fn add(&mut self, w: W) {
        if self.workspace_of(&w).is_none() {
            self.dirty |= self.stacks[self.active].is_empty();
            self.stacks[self.active].push(w.clone());
        }
        self.focus(&w);
    }

    /// Puts a window (from another set of workspaces) on workspace `ws`,
    /// on top, last in the focus history. Out of range: the last one.
    pub fn put(&mut self, w: W, ws: usize) {
        if self.workspace_of(&w).is_some() {
            return;
        }
        let slot = self.order[ws.min(self.count() - 1)];
        self.dirty |= self.stacks[slot].is_empty();
        self.stacks[slot].push(w.clone());
        self.mru.push(w);
    }

    /// Forgets a window. Returns the workspace it was on.
    pub fn remove(&mut self, w: &W) -> Option<usize> {
        self.mru.retain(|x| x != w);
        let ws = self.workspace_of(w)?;
        let slot = self.order[ws];
        self.stacks[slot].retain(|x| x != w);
        self.dirty |= self.stacks[slot].is_empty();
        Some(ws)
    }

    /// Records focus: raises the window in its stack and moves it to the
    /// front of the focus history. Unknown windows are ignored.
    pub fn focus(&mut self, w: &W) {
        let Some(ws) = self.workspace_of(w) else { return };
        let stack = &mut self.stacks[self.order[ws]];
        stack.retain(|x| x != w);
        stack.push(w.clone());
        self.mru.retain(|x| x != w);
        self.mru.insert(0, w.clone());
    }

    /// The most recently focused window on the active workspace.
    pub fn focused(&self) -> Option<&W> {
        self.mru.iter().find(|w| self.stacks[self.active].contains(w))
    }

    /// Switches workspace. Returns None if `ws` is out of range or already active.
    pub fn switch_to(&mut self, ws: usize) -> Option<Switch<W>> {
        let slot = self.slot(ws)?;
        if slot == self.active {
            return None;
        }
        let hide = self.stacks[self.active].clone();
        self.active = slot;
        Some(Switch { hide, show: self.stacks[slot].clone() })
    }

    /// Moves a window to another workspace (on top of its stack). Returns
    /// true if the window must now be hidden because that workspace is not
    /// visible. Out-of-range targets and unknown windows are ignored.
    pub fn move_to(&mut self, w: &W, ws: usize) -> bool {
        if ws >= self.count() {
            return false;
        }
        let Some(from) = self.workspace_of(w) else { return false };
        if from == ws {
            return false;
        }
        let (from, to) = (self.order[from], self.order[ws]);
        self.dirty |= self.stacks[to].is_empty();
        self.stacks[from].retain(|x| x != w);
        self.dirty |= self.stacks[from].is_empty();
        self.stacks[to].push(w.clone());
        to != self.active
    }

    /// Every window, most recently focused first (for SUPER+TAB).
    pub fn mru(&self) -> &[W] {
        &self.mru
    }

    /// The window to focus when an app's dock icon is clicked: its most
    /// recently used window, or, if one of its windows is already focused,
    /// the next one (wrapping), so repeated clicks cycle through them.
    pub fn next_for_app<K: PartialEq>(&self, app: impl Fn(&W) -> K, key: &K, focused: Option<&W>) -> Option<W> {
        let windows: Vec<&W> = self.mru.iter().filter(|w| app(w) == *key).collect();
        let current = focused.and_then(|f| windows.iter().position(|w| *w == f));
        match current {
            // MRU order puts the focused window first, so "next" means the
            // least recently used one; cycling from the back visits them all.
            Some(_) if windows.len() > 1 => windows.last().map(|w| (*w).clone()),
            Some(i) => Some(windows[i].clone()),
            None => windows.first().map(|w| (*w).clone()),
        }
    }

    /// Windows grouped by application, apps ordered by their most recently
    /// focused window (for ALT+TAB).
    pub fn mru_by_app<K: PartialEq>(&self, app: impl Fn(&W) -> K) -> Vec<(K, Vec<W>)> {
        let mut groups: Vec<(K, Vec<W>)> = Vec::new();
        for w in &self.mru {
            let k = app(w);
            match groups.iter_mut().find(|(g, _)| *g == k) {
                Some((_, ws)) => ws.push(w.clone()),
                None => groups.push((k, vec![w.clone()])),
            }
        }
        groups
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    #[should_panic]
    fn zero_workspaces_panics() {
        let _ = Workspaces::<u32>::new(0);
    }

    #[test]
    fn new_windows_go_to_active_workspace_and_take_focus() {
        let mut w = Workspaces::new(3);
        w.add(1);
        w.add(2);
        assert_eq!(w.active_windows(), &[1, 2]);
        assert_eq!(w.focused(), Some(&2));
        assert_eq!(w.mru(), &[2, 1]);
    }

    #[test]
    fn dynamic_keeps_slots_while_displayed_numbers_close_the_gap() {
        let mut w = Workspaces::new(4);
        assert!(w.reconcile(true));
        assert_eq!(w.slots(), &[0]);
        for window in 1..=3 {
            w.switch_to(window - 1);
            w.add(window);
            w.reconcile(true);
        }
        w.remove(&2);
        assert!(w.reconcile(true));
        assert_eq!(w.slots(), &[0, 2, 3]);
        assert_eq!(w.active(), 1);
        assert_eq!(w.focused(), Some(&3));
        assert_eq!(w.workspace_of(&3), Some(1));
        assert!(w.reconcile(false));
        assert_eq!(w.slots(), &[0, 1, 2, 3]);
        assert_eq!(w.active(), 2);
        assert_eq!(w.focused(), Some(&3));
    }

    #[test]
    fn an_empty_selected_spare_stays_but_an_emptied_workspace_moves_focus() {
        let mut w = Workspaces::new(3);
        w.reconcile(true);
        w.add('a');
        w.reconcile(true);
        w.switch_to(1);
        assert!(!w.reconcile(true));
        assert!(w.active_windows().is_empty());

        w.add('b');
        w.reconcile(true);
        w.switch_to(2);
        w.add('c');
        w.reconcile(true);
        assert_eq!(w.slots(), &[0, 1, 2], "at capacity");
        w.remove(&'c');
        assert!(w.reconcile(true), "must refocus even if the displayed order didn't change");
        assert_eq!(w.focused(), Some(&'b'));
        assert_eq!(w.slots(), &[0, 1, 2], "last slot is the spare again");

        w.remove(&'b');
        w.reconcile(true);
        assert_eq!(w.focused(), Some(&'a'));
        assert_eq!(w.slots(), &[0, 2]);
        w.switch_to(1);
        w.remove(&'a');
        w.reconcile(true);
        assert_eq!(w.slots(), &[2], "stays on the intentionally empty desktop");
        assert_eq!(w.active(), 0);
    }

    #[test]
    fn closing_the_last_window_keeps_the_existing_spare() {
        let mut w = Workspaces::new(3);
        w.reconcile(true);
        w.add('a');
        w.reconcile(true);
        w.remove(&'a');
        assert!(w.reconcile(true));
        assert_eq!(w.slots(), &[1]);
        assert_eq!(w.active_slot(), 1);
    }

    #[test]
    fn opting_in_compacts_existing_fixed_workspaces_and_breaks_focus_ties_to_the_left() {
        let mut w = Workspaces::new(9);
        w.put('a', 2);
        w.put('b', 4);
        w.switch_to(3);
        w.reconcile(true);
        assert_eq!(w.slots(), &[2, 4, 0]);
        assert_eq!(w.focused(), Some(&'a'));
        w.reconcile(false);
        assert_eq!(w.active(), 2);
        assert_eq!(w.windows(4), &['b']);
    }

    #[test]
    fn adding_twice_does_not_duplicate() {
        let mut w = Workspaces::new(1);
        w.add(1);
        w.add(2);
        w.add(1);
        assert_eq!(w.active_windows(), &[2, 1]);
        assert_eq!(w.mru(), &[1, 2]);
    }

    #[test]
    fn focus_raises_and_updates_history() {
        let mut w = Workspaces::new(1);
        w.add(1);
        w.add(2);
        w.add(3);
        w.focus(&1);
        assert_eq!(w.active_windows(), &[2, 3, 1]);
        assert_eq!(w.mru(), &[1, 3, 2]);
        w.focus(&99); // unknown: ignored
        assert_eq!(w.mru(), &[1, 3, 2]);
    }

    #[test]
    fn switching_reports_what_to_hide_and_show() {
        let mut w = Workspaces::new(3);
        w.add(1);
        w.add(2);
        let s = w.switch_to(1).unwrap();
        assert_eq!(s, Switch { hide: vec![1, 2], show: vec![] });
        w.add(3);
        let s = w.switch_to(0).unwrap();
        assert_eq!(s, Switch { hide: vec![3], show: vec![1, 2] });
        assert_eq!(w.active(), 0);
    }

    #[test]
    fn switching_to_same_or_missing_workspace_is_a_no_op() {
        let mut w = Workspaces::<u32>::new(2);
        assert_eq!(w.switch_to(0), None);
        assert_eq!(w.switch_to(2), None);
        assert_eq!(w.active(), 0);
    }

    #[test]
    fn focused_is_per_workspace() {
        let mut w = Workspaces::new(2);
        w.add(1);
        w.switch_to(1);
        assert_eq!(w.focused(), None, "empty workspace has no focus");
        w.add(2);
        assert_eq!(w.focused(), Some(&2));
        w.switch_to(0);
        assert_eq!(w.focused(), Some(&1));
    }

    #[test]
    fn move_to_other_workspace_hides_window() {
        let mut w = Workspaces::new(3);
        w.add(1);
        w.add(2);
        assert!(w.move_to(&2, 2));
        assert_eq!(w.windows(0), &[1]);
        assert_eq!(w.windows(2), &[2]);
        assert_eq!(w.workspace_of(&2), Some(2));
        // Moving onto the visible workspace doesn't hide it.
        w.switch_to(2);
        assert!(!w.move_to(&1, 2));
        assert_eq!(w.windows(2), &[2, 1]);
    }

    #[test]
    fn move_to_ignores_bad_input() {
        let mut w = Workspaces::new(2);
        w.add(1);
        assert!(!w.move_to(&1, 5), "out of range");
        assert!(!w.move_to(&1, 0), "already there");
        assert!(!w.move_to(&7, 1), "unknown window");
        assert_eq!(w.windows(0), &[1]);
    }

    #[test]
    fn remove_forgets_everywhere() {
        let mut w = Workspaces::new(2);
        w.add(1);
        w.add(2);
        w.move_to(&1, 1);
        assert_eq!(w.remove(&1), Some(1));
        assert_eq!(w.windows(1), &[] as &[i32]);
        assert_eq!(w.mru(), &[2]);
        assert_eq!(w.remove(&1), None);
    }

    #[test]
    fn mru_by_app_groups_in_recency_order() {
        // (app, window id)
        let mut w = Workspaces::new(2);
        for x in [("browser", 1), ("term", 2), ("browser", 3), ("code", 4)] {
            w.add(x);
        }
        w.focus(&("term", 2));
        // MRU: term2, code4, browser3, browser1
        let groups = w.mru_by_app(|(app, _)| *app);
        let apps: Vec<_> = groups.iter().map(|(a, ws)| (*a, ws.len())).collect();
        assert_eq!(apps, vec![("term", 1), ("code", 1), ("browser", 2)]);
        assert_eq!(groups[2].1, vec![("browser", 3), ("browser", 1)]);
    }

    #[test]
    fn next_for_app_cycles_through_an_apps_windows() {
        let mut w = Workspaces::new(2);
        for x in [("term", 1), ("browser", 2), ("term", 3)] {
            w.add(x);
        }
        fn app(w: &(&'static str, i32)) -> &'static str {
            w.0
        }
        // Not focused on a terminal: go to the most recent terminal.
        w.focus(&("browser", 2));
        assert_eq!(w.next_for_app(app, &"term", Some(&("browser", 2))), Some(("term", 3)));
        // Clicking again while a terminal is focused cycles to the other one...
        w.focus(&("term", 3));
        assert_eq!(w.next_for_app(app, &"term", Some(&("term", 3))), Some(("term", 1)));
        // ...and back again, visiting every window.
        w.focus(&("term", 1));
        assert_eq!(w.next_for_app(app, &"term", Some(&("term", 1))), Some(("term", 3)));
        // Single window: stays on it.
        assert_eq!(w.next_for_app(app, &"browser", Some(&("browser", 2))), Some(("browser", 2)));
        // Unknown app: nothing.
        assert_eq!(w.next_for_app(app, &"code", None), None);
    }
}
