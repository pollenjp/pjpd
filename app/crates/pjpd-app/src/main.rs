#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod disk;
mod external_link;
#[cfg(test)]
mod testing;
#[cfg(all(test, windows))]
mod webview_tests;

use std::path::{Path, PathBuf};

use disk::{ensure_writable_target, FileState, LoadedDiagram, SaveOutcome, Stamp};
use pjpd_core::examples::{
    canonical_example_id, discover_examples_dir, list_examples_in_dir,
    load_example_localized_from_dir, ExampleMeta,
};
use serde::Serialize;
use tauri::webview::{NewWindowResponse, WebviewWindowBuilder};
use tauri::{AppHandle, Manager, State, Window, Wry};
use tauri_plugin_dialog::DialogExt;

struct AppState {
    initial_file: Option<PathBuf>,
    examples_dir: Option<PathBuf>,
}

/// The file given at the start: the diagram in it, or why it cannot be read. The page needs the path in both cases, because
/// it opens the file as soon as it can be read.
#[derive(Debug, Serialize)]
struct InitialFile {
    path: String,
    diagram: Option<LoadedDiagram>,
    error: Option<String>,
}

impl InitialFile {
    fn read(path: &Path, examples_dir: Option<&Path>) -> Self {
        let (diagram, error) = match disk::read(path, examples_dir) {
            Ok(diagram) => (Some(diagram), None),
            Err(error) => (None, Some(error)),
        };
        Self {
            path: path.to_string_lossy().into_owned(),
            diagram,
            error,
        }
    }
}

#[tauri::command]
async fn get_initial_file(state: State<'_, AppState>) -> Result<Option<InitialFile>, String> {
    let Some(path) = state.initial_file.clone() else {
        return Ok(None);
    };
    let examples_dir = state.examples_dir.clone();
    off_main_thread(move || InitialFile::read(&path, examples_dir.as_deref()))
        .await
        .map(Some)
}

#[tauri::command]
async fn read_diagram_file(
    path: String,
    state: State<'_, AppState>,
) -> Result<LoadedDiagram, String> {
    let examples_dir = state.examples_dir.clone();
    off_main_thread(move || disk::read(Path::new(&path), examples_dir.as_deref())).await?
}

/// Runs file work off the main thread: a share that does not answer must not freeze the window.
async fn off_main_thread<T: Send + 'static>(
    work: impl FnOnce() -> T + Send + 'static,
) -> Result<T, String> {
    tauri::async_runtime::spawn_blocking(work)
        .await
        .map_err(|e| format!("file task failed: {e}"))
}

/// Says whether `path` still holds the content that the page knows (`seen`), and hands over what it holds instead.
#[tauri::command]
async fn check_diagram_file(
    path: String,
    seen: Option<Stamp>,
    trust_meta: bool,
    state: State<'_, AppState>,
) -> Result<FileState, String> {
    let examples_dir = state.examples_dir.clone();
    off_main_thread(move || {
        disk::check(
            Path::new(&path),
            seen.as_ref(),
            trust_meta,
            examples_dir.as_deref(),
        )
    })
    .await
}

/// Saves the diagram, unless `path` holds other content than `known`, the hash of the stamp that the page has. Without
/// `known`, the user has chosen the file in the Save As dialog.
#[tauri::command]
async fn save_diagram_file(
    path: String,
    content: String,
    known: Option<String>,
    state: State<'_, AppState>,
) -> Result<SaveOutcome, String> {
    let examples_dir = state.examples_dir.clone();
    off_main_thread(move || {
        let target = Path::new(&path);
        ensure_writable_target(target, examples_dir.as_deref())?;
        disk::save(target, &content, known.as_deref())
    })
    .await?
}

#[tauri::command]
async fn open_file_dialog(
    app: AppHandle,
    state: State<'_, AppState>,
) -> Result<Option<LoadedDiagram>, String> {
    let examples_dir = state.examples_dir.clone();
    let picked = tauri::async_runtime::spawn_blocking(move || {
        app.dialog()
            .file()
            .add_filter("pJPD Diagrams", &["pjpdjson", "json"])
            .add_filter("All Files", &["*"])
            .blocking_pick_file()
    })
    .await
    .map_err(|e| format!("file dialog task failed: {e}"))?;

    let Some(fp) = picked else {
        return Ok(None);
    };
    let path = fp
        .into_path()
        .map_err(|e| format!("selected file is not a local path: {e}"))?;
    disk::read(&path, examples_dir.as_deref()).map(Some)
}

/// Asks where to save. The page writes the file afterwards, with what is on screen by then.
#[tauri::command]
async fn save_file_dialog(
    app: AppHandle,
    default_name: Option<String>,
) -> Result<Option<String>, String> {
    let suggested = default_name
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or("diagram.pjpdjson")
        .to_string();

    let picked = tauri::async_runtime::spawn_blocking(move || {
        app.dialog()
            .file()
            .set_file_name(&suggested)
            .add_filter("pJPD Diagram (*.pjpdjson)", &["pjpdjson"])
            .add_filter("JSON (*.json)", &["json"])
            .blocking_save_file()
    })
    .await
    .map_err(|e| format!("save dialog task failed: {e}"))?;

    let Some(fp) = picked else {
        return Ok(None);
    };
    let path = fp
        .into_path()
        .map_err(|e| format!("selected destination is not a local path: {e}"))?;
    Ok(Some(path.to_string_lossy().into_owned()))
}

#[tauri::command]
fn list_examples(state: State<'_, AppState>) -> Result<Vec<ExampleMeta>, String> {
    let Some(ref dir) = state.examples_dir else {
        return Ok(Vec::new());
    };
    list_examples_in_dir(dir).map_err(|e| format!("failed to list examples: {e}"))
}

#[tauri::command]
fn load_example(
    id: String,
    lang: Option<String>,
    state: State<'_, AppState>,
) -> Result<LoadedDiagram, String> {
    let dir = state
        .examples_dir
        .as_deref()
        .ok_or_else(|| "examples directory is not available".to_string())?;
    let canonical_id = canonical_example_id(&id).to_string();
    let (_path, content) = load_example_localized_from_dir(dir, &id, lang.as_deref())
        .map_err(|e| format!("failed to load example {id}: {e}"))?;
    Ok(LoadedDiagram {
        path: None,
        content,
        read_only: true,
        example_id: Some(canonical_id),
        stamp: None,
    })
}

#[tauri::command]
fn set_window_title(window: Window, title: String) -> Result<(), String> {
    window
        .set_title(&title)
        .map_err(|e| format!("failed to set window title: {e}"))
}

fn parse_initial_file_arg() -> Option<PathBuf> {
    for arg in std::env::args_os().skip(1) {
        let s = arg.to_string_lossy();
        if s.starts_with('-') {
            continue;
        }
        let p = PathBuf::from(arg);
        // The window goes on reading this file, also after a file dialog changed the working directory of the process.
        return Some(std::path::absolute(&p).unwrap_or(p));
    }
    None
}

fn resolve_examples_dir(app: &AppHandle) -> Option<PathBuf> {
    let mut candidates = Vec::new();
    if let Ok(res_dir) = app.path().resource_dir() {
        candidates.push(res_dir.join("examples"));
    }
    if let Ok(exe) = std::env::current_exe() {
        if let Some(exe_dir) = exe.parent() {
            candidates.push(exe_dir.join("examples"));
            candidates.push(exe_dir.join("resources").join("examples"));
        }
    }
    // Development fallback: staged app/resources/examples and repository root examples/.
    let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    if let Some(app_dir) = manifest_dir.parent().and_then(Path::parent) {
        candidates.push(app_dir.join("resources").join("examples"));
        if let Some(repo_root) = app_dir.parent() {
            candidates.push(repo_root.join("examples"));
        }
    }
    discover_examples_dir(&candidates)
}

/// Creates the window that `tauri.conf.json` describes (`"create": false` there keeps Tauri from doing it).
///
/// Building it here allows a new-window handler, without which the webview drops every `target="_blank"` link. Call it
/// only after `AppState` is managed: the page invokes commands as soon as it loads. `adjust` gets the last word on the
/// window (the tests keep theirs hidden).
fn create_main_window(app: &AppHandle, adjust: AdjustWindow) -> tauri::Result<()> {
    let config = app
        .config()
        .app
        .windows
        .iter()
        .find(|w| w.label == "main")
        .ok_or(tauri::Error::WindowNotFound)?;
    let window = WebviewWindowBuilder::from_config(app, config)?.on_new_window(|url, _features| {
        external_link::open_external(&url);
        NewWindowResponse::Deny
    });
    adjust(window).build()?;
    Ok(())
}

type MainWindow<'a> = WebviewWindowBuilder<'a, Wry, AppHandle>;
type AdjustWindow = Box<dyn for<'a> FnOnce(MainWindow<'a>) -> MainWindow<'a> + Send>;

fn app(initial_file: Option<PathBuf>, adjust: AdjustWindow) -> tauri::Builder<Wry> {
    tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .setup(move |app| {
            let examples_dir = resolve_examples_dir(app.handle());
            app.manage(AppState {
                initial_file,
                examples_dir,
            });
            create_main_window(app.handle(), adjust)?;
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            get_initial_file,
            read_diagram_file,
            check_diagram_file,
            save_diagram_file,
            open_file_dialog,
            save_file_dialog,
            list_examples,
            load_example,
            set_window_title,
        ])
}

fn main() {
    app(parse_initial_file_arg(), Box::new(|window| window))
        .run(tauri::generate_context!())
        .expect("error while running pJPD desktop application");
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testing::TempDir;
    use serde_json::json;
    use std::collections::BTreeSet;
    use std::fs;

    /// `build.rs` stages `examples/<id>[.ja].pjpd.json` of the repository as `<id>[.ja].pjpdjson` (never
    /// `<id>.pjpd.pjpdjson`), and leaves nothing else in the folder that the app bundles.
    #[test]
    fn staged_examples_are_the_repository_examples_as_pjpdjson() {
        let names_in = |dir: &Path| -> BTreeSet<String> {
            fs::read_dir(dir)
                .unwrap()
                .map(|e| e.unwrap().file_name().into_string().unwrap())
                .collect()
        };
        let app_dir = Path::new(env!("CARGO_MANIFEST_DIR"))
            .ancestors()
            .nth(2)
            .unwrap();
        let expected: BTreeSet<String> = names_in(&app_dir.join("../examples"))
            .iter()
            .filter_map(|name| name.strip_suffix(".pjpd.json"))
            .map(|id| format!("{id}.pjpdjson"))
            .collect();
        assert_eq!(expected.len(), 30);
        assert!(expected.contains("webapp.pjpdjson") && expected.contains("webapp.ja.pjpdjson"));
        assert_eq!(names_in(&app_dir.join("resources/examples")), expected);
    }

    /// The shape that the desktop bridge of `index.html` reads (`scripts/fake-tauri.js` answers in it too).
    #[test]
    fn the_page_gets_the_path_of_the_first_file_even_when_it_cannot_be_read() {
        let dir = TempDir::new("initial");
        let file = dir.path().join("d.json");
        let get = || serde_json::to_value(InitialFile::read(&file, None)).unwrap();

        let missing = get();
        assert_eq!(missing["path"], json!(file.to_str()));
        assert_eq!(missing["diagram"], json!(null));
        assert!(missing["error"].as_str().unwrap().contains("d.json"));

        fs::write(&file, "{}").unwrap();
        let there = get();
        assert_eq!(there["diagram"]["content"], json!("{}"));
        assert_eq!(there["error"], json!(null));
    }
}
