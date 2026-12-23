//! Local diagnostic only. Missing buffering headers do not identify the serving model.
use std::collections::VecDeque;
use std::sync::Mutex;
use std::sync::OnceLock;

type History = VecDeque<Option<bool>>;
static HISTORY: OnceLock<Mutex<History>> = OnceLock::new();

pub(crate) fn record(sample: Option<bool>) {
    if let Some(history) = HISTORY.get()
        && let Ok(mut history) = history.lock()
    {
        push(&mut history, sample);
    }
}

fn push(history: &mut History, sample: Option<bool>) {
    if history.len() == 20 {
        history.pop_front();
    }
    history.push_back(sample);
}

/// Start passive collection on first rendering. Latest completed response on the right.
pub fn status(window: usize) -> String {
    let history = HISTORY.get_or_init(|| Mutex::new(History::with_capacity(20)));
    history.lock().map(|h| render(&h, window)).unwrap_or_else(|_| "HDR ?".into())
}

fn render(history: &History, window: usize) -> String {
    let mut marks = String::new();
    let mut valid = 0;
    let mut missing = 0;
    for sample in history.iter().skip(history.len().saturating_sub(window)) {
        marks.push(match sample {
            Some(true) => {
                valid += 1;
                '●'
            }
            Some(false) => {
                valid += 1;
                missing += 1;
                '×'
            }
            None => '?',
        });
    }
    if valid == 0 {
        return format!("HDR {marks}—");
    }
    let percent = (missing * 100 + valid / 2) / valid;
    format!("HDR {marks} ×{missing}/{valid} {percent}%")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn windows_and_missing_rate() {
        let mut h = History::new();
        push(&mut h, None);
        assert_eq!(render(&h, 10), "HDR ?—");
        push(&mut h, Some(true));
        push(&mut h, Some(false));
        assert_eq!(render(&h, 10), "HDR ?●× ×1/2 50%");
        for _ in 0..18 {
            push(&mut h, Some(true));
        }
        assert_eq!(h.len(), 20);
        assert!(render(&h, 10).ends_with("×0/10 0%"));
        assert!(render(&h, 20).ends_with("×1/20 5%"));
    }
}
