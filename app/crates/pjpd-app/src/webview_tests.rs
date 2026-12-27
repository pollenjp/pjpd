//! The app itself in a real WebView2: its page, its commands and files on disk, in a window that is never shown.
//!
//! `go tool test` checks the page against a stand-in for the app (`scripts/fake-tauri.js`). This checks what the
//! stand-in cannot: that the page and the commands understand each other, and what WebView2 lets the page do.

use std::fs;
use std::panic::{catch_unwind, resume_unwind, AssertUnwindSafe};
use std::path::{Path, PathBuf};
use std::sync::mpsc;
use std::time::{Duration, Instant};

use serde_json::{json, Value};
use tauri::{Manager, WebviewWindow};

use crate::testing::TempDir;

/// The page of the app under test.
struct Page(WebviewWindow);

impl Page {
    /// The value of a JavaScript expression in the page (`null` when it throws).
    fn eval(&self, js: &str) -> Value {
        let (tx, rx) = mpsc::channel();
        self.0
            .eval_with_callback(js, move |json| {
                let _ = tx.send(json);
            })
            .unwrap();
        let json = rx
            .recv_timeout(Duration::from_secs(30))
            .unwrap_or_else(|_| panic!("the page did not answer: {js}"));
        serde_json::from_str(&json).unwrap_or(Value::Null)
    }

    #[track_caller]
    fn wait_for(&self, js: &str) {
        let end = Instant::now() + Duration::from_secs(60);
        while self.eval(js) != Value::Bool(true) {
            assert!(Instant::now() < end, "still not true: {js}");
            std::thread::sleep(Duration::from_millis(50));
        }
    }

    fn press_ctrl_s(&self) {
        self.eval(
            "document.dispatchEvent(new KeyboardEvent('keydown',{key:'s',ctrlKey:true,bubbles:true,cancelable:true}))",
        );
    }
}

/// WebView2 uses its profile until this process ends, so that nothing can remove it afterwards: it goes next to the test
/// binary, under `target`, and the next run starts with an empty one.
fn profile_dir(test: &str) -> PathBuf {
    let dir = std::env::current_exe()
        .unwrap()
        .with_file_name(format!("webview-profile-{test}"));
    let _ = fs::remove_dir_all(&dir);
    dir
}

/// Runs the app on `file` and gives its page to `scenario`, on another thread. Returns once the app has ended.
fn with_app(test: &str, file: &Path, scenario: impl FnOnce(&Page) + Send + 'static) {
    if let Err(e) = tauri::webview_version() {
        assert!(std::env::var_os("CI").is_none(), "no WebView2 runtime: {e}");
        eprintln!("skipped: no WebView2 runtime ({e})");
        return;
    }
    let data_dir = profile_dir(test);
    let app = crate::app(
        Some(file.to_path_buf()),
        Box::new(move |window| {
            window
                .visible(false)
                .focused(false)
                .skip_taskbar(true)
                .data_directory(data_dir)
        }),
    )
    .any_thread()
    .build(tauri::generate_context!())
    .unwrap();

    let handle = app.handle().clone();
    let (ready_tx, ready_rx) = mpsc::channel();
    let driver = std::thread::spawn(move || {
        let result = catch_unwind(AssertUnwindSafe(|| {
            ready_rx
                .recv_timeout(Duration::from_secs(60))
                .expect("the app did not start");
            scenario(&Page(handle.get_webview_window("main").unwrap()));
        }));
        handle.exit(0);
        result
    });
    app.run_return(move |_, event| {
        if let tauri::RunEvent::Ready = event {
            let _ = ready_tx.send(());
        }
    });
    if let Err(panic) = driver.join().unwrap() {
        resume_unwind(panic);
    }
}

fn diagram(label: &str) -> String {
    json!({
        "id": "webview-test",
        "nodes": [
            {"id": "a", "label": label, "kind": "service", "x": 0, "y": 0},
            {"id": "b", "label": "b", "kind": "db", "x": 300, "y": 0},
        ],
        "edges": [{"id": "ab", "from": "a", "to": "b"}],
    })
    .to_string()
}

fn label_in(file: &Path) -> Value {
    let saved: Value = serde_json::from_str(&fs::read_to_string(file).unwrap())
        .expect("a saved file has to be JSON");
    saved["nodes"][0]["label"].clone()
}

#[test]
fn the_open_file_is_reloaded_saved_and_never_overwritten_unseen() {
    let dir = TempDir::new("webview");
    let file = dir.path().join("diagram 図.pjpdjson");
    fs::write(&file, diagram("first")).unwrap();

    let open = file.clone();
    with_app("reload", &file, move |page| {
        page.wait_for("META.id==='webview-test'&&nodeById('a').label==='first'");

        // Something else writes the file: the window loads it, at the same zoom and position.
        page.eval("view={x:-50,y:-60,k:1.5};applyView()");
        fs::write(&open, diagram("from outside")).unwrap();
        page.wait_for("nodeById('a').label==='from outside'");
        assert_eq!(page.eval("view"), json!({"x": -50, "y": -60, "k": 1.5}));

        // A save goes into the file, and does not come back as a change.
        page.eval("push();nodeById('a').label='mine';renderAll()");
        page.wait_for("document.title.startsWith('* ')");
        page.press_ctrl_s();
        page.wait_for("!document.title.startsWith('* ')");
        assert_eq!(label_in(&open), "mine");
        let steps = page.eval("hist.length");
        std::thread::sleep(Duration::from_millis(1500));
        assert_eq!(page.eval("hist.length"), steps);

        // A save that meets a change nobody has seen asks, and writes only once it is told to.
        page.eval("push();nodeById('a').label='mine again';renderAll()");
        fs::write(&open, diagram("theirs")).unwrap();
        page.press_ctrl_s();
        page.wait_for("document.getElementById('diskBar').className==='conflict'");
        assert_eq!(label_in(&open), "theirs");
        page.wait_for("!document.getElementById('dbClose').hidden"); // the question about the save
        page.eval("document.getElementById('dbKeep').click()");
        page.wait_for("!document.title.startsWith('* ')");
        assert_eq!(label_in(&open), "mine again");
    });
    assert_eq!(
        fs::read_dir(dir.path()).unwrap().count(),
        1,
        "temporary files are left behind"
    );
}
