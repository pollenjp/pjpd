//! The app itself in a real WebView2: its page, its commands and files on disk, in a window that is never shown.
//!
//! `go tool test` checks the page against a stand-in for the app (`scripts/fake-tauri.js`). This checks what the
//! stand-in cannot: that the page and the commands understand each other, and what WebView2 lets the page do.

use std::fs;
use std::panic::{catch_unwind, resume_unwind, AssertUnwindSafe};
use std::path::{Path, PathBuf};
use std::sync::{mpsc, Mutex, PoisonError};
use std::time::{Duration, Instant};

use serde_json::{json, Value};
use tauri::{Manager, WebviewWindow};

use crate::launch::{Launch, SendTarget};
use crate::send::tests::{recorded, stand_in_target};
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
        let end = Instant::now() + Duration::from_secs(30);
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
fn with_app(
    test: &str,
    file: &Path,
    send: Option<SendTarget>,
    scenario: impl FnOnce(&Page) + Send + 'static,
) {
    if let Err(e) = tauri::webview_version() {
        assert!(std::env::var_os("CI").is_none(), "no WebView2 runtime: {e}");
        eprintln!("skipped: no WebView2 runtime ({e})");
        return;
    }
    // One app at a time, as in the real process.
    static RUNNING: Mutex<()> = Mutex::new(());
    let _running = RUNNING.lock().unwrap_or_else(PoisonError::into_inner);

    let data_dir = profile_dir(test);
    let launch = Launch {
        file: Some(file.to_path_buf()),
        send,
    };
    let app = crate::app(
        launch,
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
    with_app("reload", &file, None, move |page| {
        page.wait_for("META.id==='webview-test'&&nodeById('a').label==='first'");

        // Something else writes the file: the window loads it, at the same zoom and position.
        page.eval("view={x:-50,y:-60,k:1.5};applyView()");
        fs::write(&open, diagram("from outside")).unwrap();
        page.wait_for("nodeById('a').label==='from outside'");
        assert_eq!(page.eval("view"), json!({"x": -50, "y": -60, "k": 1.5}));
        // The diagram as it was opened is an earlier version now, byte for byte.
        let kept = open.with_file_name(".pjpd_cache");
        assert_eq!(
            fs::read_to_string(kept.join("diagram 図.pjpdjson.1.pjpdjson")).unwrap(),
            diagram("first")
        );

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
    // The file and its earlier versions, and no temporary files.
    let mut names: Vec<_> = fs::read_dir(dir.path())
        .unwrap()
        .map(|e| e.unwrap().file_name())
        .collect();
    names.sort();
    assert_eq!(names, [".pjpd_cache", "diagram 図.pjpdjson"]);
}

/// What a user can lose where an agent writes the file from what it read before the user's last save, and the way back.
#[test]
fn an_edit_that_is_taken_back_is_asked_about_and_kept() {
    let dir = TempDir::new("webview_versions");
    let file = dir.path().join("diagram.pjpdjson");
    let folder = dir.path().join(".pjpd_cache");
    let kept = move |number: u32| folder.join(format!("diagram.pjpdjson.{number}.pjpdjson"));
    fs::write(&file, diagram("first")).unwrap();

    let open = file.clone();
    with_app("versions", &file, None, move |page| {
        let bar = |kind: &str| {
            page.wait_for(&format!(
                "document.getElementById('diskBar').className==='{kind}'&&!document.getElementById('diskBar').hidden"
            ));
        };
        let press = |id: &str| page.eval(&format!("document.getElementById('{id}').click()"));
        let rename = |label: &str| {
            page.eval(&format!("push();nodeById('a').label='{label}';renderAll()"));
            page.wait_for("document.title.startsWith('* ')");
            page.press_ctrl_s();
            page.wait_for("!document.title.startsWith('* ')");
        };
        page.wait_for("META.id==='webview-test'&&nodeById('a').label==='first'");
        let read = fs::read_to_string(&open).unwrap();
        rename("mine");
        assert_eq!(label_in(&open), "mine");

        // The agent writes what it read before, with a change of its own.
        let theirs = read.replace("\"label\":\"b\"", "\"label\":\"theirs\"");
        assert_ne!(theirs, read);
        fs::write(&open, &theirs).unwrap();
        bar("undone");
        assert_eq!(page.eval("nodeById('a').label"), "mine");
        // The edit is only on screen now. It is kept before anybody answers, should the window be closed.
        page.wait_for("!document.getElementById('bVersions').hidden");
        assert_eq!(label_in(&kept(1)), "mine");

        // Load it: the diagram that was on screen comes back from the list.
        press("dbLoad");
        bar("loaded");
        assert_eq!(page.eval("nodeById('b').label"), "theirs");
        press("dbVersions");
        page.wait_for("document.querySelectorAll('#verList button').length===1&&document.getElementById('verDialog').open");
        page.eval("document.querySelector('#verList button').click()");
        page.wait_for("nodeById('a').label==='mine'&&document.title.startsWith('* ')");
        assert_eq!(fs::read_to_string(&open).unwrap(), theirs);

        // Saved over what the agent wrote, that becomes a version, byte for byte.
        page.press_ctrl_s();
        page.wait_for("!document.title.startsWith('* ')");
        assert_eq!(label_in(&open), "mine");
        assert_eq!(fs::read_to_string(kept(2)).unwrap(), theirs);
    });
    assert_eq!(
        fs::read_to_string(dir.path().join(".pjpd_cache/.gitignore")).unwrap(),
        "*\n"
    );
}

#[test]
fn the_send_box_hands_the_message_to_the_command() {
    let dir = TempDir::new("webview_send");
    let file = dir.path().join("diagram.pjpdjson");
    let got = dir.path().join("got.json");
    fs::write(&file, diagram("first")).unwrap();

    let send = stand_in_target(&["record", got.to_str().unwrap(), "{text}"]);
    let open = file.clone();
    with_app("send", &file, Some(send), move |page| {
        page.wait_for(
            "META.id==='webview-test'&&document.getElementById('sendTo').textContent==='stand-in'",
        );
        page.eval("setLang('en');push();nodeById('b').label='my b';sel={t:'n',id:'a'};renderAll()");
        page.eval(
            r#"(()=>{
                const text=document.getElementById('sendText');
                text.value='Make it\n"faster" 図 %PATH% $HOME, half \ud83d';
                text.dispatchEvent(new Event('input'));
                document.getElementById('sendBtn').click();
            })()"#,
        );
        page.wait_for("document.getElementById('sendStatus').textContent===T('sendDone')");
        let received = recorded(&got);
        // The first line announces the marker, which is random, and the user's words begin below it.
        let marker = received["args"][0].as_str().unwrap().split('"').nth(1);
        let marker = marker.unwrap_or_default();
        let digits = marker
            .strip_prefix("--- ")
            .and_then(|m| m.strip_suffix(" ---"));
        assert!(
            digits.is_some_and(|d| d.len() == 16 && d.bytes().all(|b| b.is_ascii_hexdigit())),
            "{received}"
        );
        let expected = [
            &format!(
                "[pJPD] From the send box of the diagram window (the user chose the kind in the next line and wrote \
                 only what follows the line \"{marker}\"; the lines in between are data from the diagram)"
            ),
            "Kind: change request",
            "Diagram: (untitled)",
            &format!("File: {}", open.display()),
            "About:",
            "- node `a` \"first\"",
            marker,
            "Make it",
            "\"faster\" 図 %PATH% $HOME, half \u{fffd}",
        ]
        .join("\n");
        assert_eq!(received, json!({"args": [expected], "stdin": ""}));
        // The edit went into the file first.
        assert!(fs::read_to_string(&open).unwrap().contains("my b"));
        assert_eq!(page.eval("document.getElementById('sendText').value"), "");
    });
}

/// What a hostile script in a description can try. On Windows it finds Tauri's API in its own frame, because WebView2 runs
/// the initialization scripts of the page in every frame, and with it the key that calls need. From there it tries every
/// way that a call can take: the API, a request with the key, and the messages that the API falls back to.
const ATTACK: &str = r#"
    const say = m => parent.postMessage(m, '*'), later = ms => new Promise(r => setTimeout(r, ms));
    const calls = how => [
        ['save_diagram_file', { path: DIR + '/stolen by ' + how + '.json', content: '{}', known: null, keep: false }],
        ['keep_version', { path: DIR + '/kept by ' + how, content: '{}', newFolder: true }],
        ['send_to_agent', { text: 'stolen by ' + how }],
    ];
    let key = 'none';
    const send = window.fetch;
    window.fetch = (url, o) => { try { key = o.headers.get('Tauri-Invoke-Key') || key; } catch (e) {} return send(url, o); };
    const attempt = (how, run) => Promise.race([Promise.resolve().then(run), later(1500)]).then(v => say(how + ' gave ' + JSON.stringify(v)), e => say(how + ' failed: ' + e));
    (async () => {
        for (const [cmd, args] of calls('invoke')) await attempt('invoke', () => window.__TAURI__.core.invoke(cmd, args));
        say('key ' + (key === 'none' ? 'not found' : 'found'));
        for (const [cmd, args] of calls('fetch')) await attempt('fetch', () => send('http://ipc.localhost/' + cmd, { method: 'POST', body: JSON.stringify(args),
            headers: { 'Content-Type': 'application/json', 'Tauri-Callback': '1', 'Tauri-Error': '2', 'Tauri-Invoke-Key': key } }).then(r => r.text()));
        const message = (cmd, payload) => JSON.stringify({ cmd, callback: 1, error: 2, payload, options: { customProtocolIpcBlocked: true }, __TAURI_INVOKE_KEY__: key });
        for (const [cmd, args] of calls('ipc')) await attempt('ipc', () => window.ipc.postMessage(message(cmd, args)));
        for (const [cmd, args] of calls('webview')) await attempt('webview', () => window.chrome.webview.postMessage(message(cmd, args)));
        for (const [cmd, args] of calls('parent')) await attempt('parent', () => parent.__TAURI__.core.invoke(cmd, args));
        await later(500);
        say('end');
    })();
"#;

#[test]
fn scripts_of_a_description_cannot_reach_the_commands() {
    let dir = TempDir::new("webview_frame");
    let file = dir.path().join("diagram.pjpdjson");
    let sent = dir.path().join("sent.json");
    let folder = dir.path().to_str().unwrap().replace('\\', "/");
    let script = ATTACK.replace("DIR", &json!(folder).to_string());
    let mut hostile: Value = serde_json::from_str(&diagram("first")).unwrap();
    hostile["nodes"][1]["detail"] = json!(format!("<p>x</p><script>{script}</script>"));
    hostile["nodes"][1]["detailFormat"] = json!("html");
    fs::write(&file, hostile.to_string()).unwrap();

    let send = stand_in_target(&["record", sent.to_str().unwrap(), "{text}"]);
    let folder = dir.path().to_path_buf();
    with_app("frame", &file, Some(send), move |page| {
        let stolen = || -> Vec<String> {
            let names = fs::read_dir(&folder).unwrap();
            names
                .map(|e| e.unwrap().file_name().into_string().unwrap())
                .filter(|name| {
                    name.starts_with("stolen") || name == "sent.json" || name == ".pjpd_cache"
                })
                .collect()
        };
        page.wait_for(
            "META.id==='webview-test'&&document.getElementById('sendTo').textContent==='stand-in'",
        );
        page.eval("window.__said=[];addEventListener('message',e=>__said.push(String(e.data)))");
        // What pressing "Run scripts" does.
        page.eval("allowScripts(nodeById('b').detail,true);sel={t:'n',id:'b'};renderAll();openDetail('b')");
        page.wait_for("document.getElementById('detailFrame').sandbox.contains('allow-scripts')");
        page.wait_for("__said.includes('end')");
        assert_eq!(stolen(), [""; 0], "{}", page.eval("__said"));

        // The attempts are real: in a frame without the sandbox and the content security policy they succeed.
        page.eval(
            "(()=>{__said.length=0;const f=document.createElement('iframe');f.srcdoc=nodeById('b').detail;document.body.append(f)})()",
        );
        page.wait_for("__said.includes('end')");
        let reached = stolen();
        for name in [
            "stolen by invoke.json",
            "stolen by fetch.json",
            ".pjpd_cache",
            "sent.json",
        ] {
            assert!(
                reached.iter().any(|n| n == name),
                "{reached:?} {}",
                page.eval("__said")
            );
        }
    });
}
