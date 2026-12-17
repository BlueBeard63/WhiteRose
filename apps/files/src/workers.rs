//! Bounded filesystem workers. A slow/disconnected network mount cannot
//! create a thread per refresh or occupy the local browsing workers.
use std::{
    collections::HashMap,
    sync::{
        mpsc::{sync_channel, Receiver, SyncSender},
        Arc, Mutex, OnceLock,
    },
};

struct Work {
    owner: String,
    id: i32,
    run: Box<dyn FnOnce() + Send>,
}

pub struct Pool {
    sender: SyncSender<Work>,
    latest: Arc<Mutex<HashMap<String, i32>>>,
}

impl Pool {
    fn new(threads: usize, capacity: usize) -> Self {
        let (sender, receiver) = sync_channel::<Work>(capacity);
        let receiver = Arc::new(Mutex::new(receiver));
        let latest = Arc::new(Mutex::new(HashMap::new()));
        for _ in 0..threads {
            let (receiver, latest) = (receiver.clone(), latest.clone());
            std::thread::spawn(move || worker(receiver, latest));
        }
        Self { sender, latest }
    }

    /// Only the newest queued job for an owner runs. Active syscalls cannot
    /// always be interrupted; callers also reject old results by request id.
    /// A full queue never blocks the UI or invalidates an accepted request.
    pub fn submit(&self, owner: String, id: i32, run: impl FnOnce() + Send + 'static) -> bool {
        let mut latest = self.latest.lock().unwrap();
        let previous = latest.insert(owner.clone(), id);
        let work = Work {
            owner: owner.clone(),
            id,
            run: Box::new(run),
        };
        if self.sender.try_send(work).is_err() {
            if let Some(previous) = previous {
                latest.insert(owner, previous);
            } else {
                latest.remove(&owner);
            }
            return false;
        }
        true
    }
}

fn worker(receiver: Arc<Mutex<Receiver<Work>>>, latest: Arc<Mutex<HashMap<String, i32>>>) {
    loop {
        let work = receiver.lock().unwrap().recv();
        let Ok(work) = work else { return };
        let current = latest.lock().unwrap().get(&work.owner) == Some(&work.id);
        if current {
            (work.run)();
        }
        let mut latest = latest.lock().unwrap();
        if latest.get(&work.owner) == Some(&work.id) {
            latest.remove(&work.owner);
        }
    }
}

pub fn listings(remote: bool) -> &'static Pool {
    static LOCAL: OnceLock<Pool> = OnceLock::new();
    static REMOTE: OnceLock<Pool> = OnceLock::new();
    if remote {
        REMOTE.get_or_init(|| Pool::new(1, 32))
    } else {
        LOCAL.get_or_init(|| Pool::new(2, 32))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::{sync::mpsc::channel, time::Duration};

    #[test]
    fn queued_navigation_is_coalesced_and_capacity_is_bounded() {
        let pool = Pool::new(1, 2);
        let (entered, started) = channel();
        let (release, wait) = channel();
        assert!(pool.submit("blocked".into(), 1, move || {
            entered.send(()).unwrap();
            wait.recv().unwrap();
        }));
        started.recv_timeout(Duration::from_secs(2)).unwrap();
        let (done, results) = channel();
        let old = done.clone();
        assert!(pool.submit("pane".into(), 2, move || {
            old.send(2).unwrap();
        }));
        assert!(pool.submit("pane".into(), 3, move || {
            done.send(3).unwrap();
        }));
        assert!(!pool.submit("pane".into(), 4, || panic!("full queue ran")));
        release.send(()).unwrap();
        assert_eq!(results.recv_timeout(Duration::from_secs(2)).unwrap(), 3);
        assert!(results.recv_timeout(Duration::from_millis(50)).is_err());
    }
}
