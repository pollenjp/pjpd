//! The diagram files on disk: reading them, saving them, and noticing that something else changed them.
//!
//! The page asks about its file every half second ([`check`]) instead of being told by a file watcher, so that files on
//! network shares and in `\\wsl.localhost` work like local ones. A [`Stamp`] says which content the page knows: a save
//! hands back the stamp of what it wrote, so that a window never takes its own save for a change from outside, and a
//! save that finds other content than the page knows writes nothing ([`SaveOutcome::Conflict`]). Content that a save would
//! take away for good can be kept first (see `versions.rs`).

use std::fs;
use std::hash::{BuildHasher, DefaultHasher, Hasher, RandomState};
use std::io::{ErrorKind, Read, Write};
use std::path::{Path, PathBuf};
use std::time::UNIX_EPOCH;

use pjpd_core::examples::is_path_inside_dir;
use serde::{Deserialize, Serialize};

use crate::versions::{self, Version};

/// Larger files are not read: the page could not show them, and one that appears in the place of the open file must not
/// take the window with its unsaved edits down.
const MAX_SIZE: u64 = 100 * 1024 * 1024;

/// Which content a file had when it was read or written. The page keeps stamps and hands them back; they mean nothing to
/// another process.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Stamp {
    /// Modification time and size: while they stay the same, a check need not read the file.
    meta: String,
    /// Hash and length of the bytes: the same for the same content, whatever the modification time says.
    hash: String,
    /// Where the path led to, if it was a link (see [`save`]).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    link: Option<String>,
}

impl Stamp {
    fn new(meta: &fs::Metadata, bytes: &[u8], link: Option<&Path>) -> Self {
        Self {
            meta: meta_key(meta),
            hash: content_hash(bytes),
            link: link.map(|link| link.to_string_lossy().into_owned()),
        }
    }
}

/// Where `path` leads to, if it is a link.
pub fn link_target(path: &Path) -> Option<PathBuf> {
    let is_link = fs::symlink_metadata(path).is_ok_and(|meta| meta.is_symlink());
    is_link.then(|| fs::canonicalize(path).ok()).flatten()
}

/// `path` with the name that the file has on disk: Windows also opens a file by its name in other letters, or by a short one.
/// Not for a link, because the name of the file behind it is another one.
pub fn with_own_name(path: &Path) -> PathBuf {
    let real = fs::canonicalize(path).ok();
    match real.as_deref().and_then(Path::file_name) {
        Some(name) => path.with_file_name(name),
        None => path.to_path_buf(),
    }
}

/// `picked`, which a file dialog has given, or `open` if that is the same file: the page knows the open file by its path, and the
/// dialog may write it in other letters or with other separators.
pub fn in_words_of(open: Option<&Path>, picked: PathBuf) -> PathBuf {
    let letters = |path: &Path| -> Vec<String> {
        let parts = path.components().map(|part| part.as_os_str());
        parts.map(|p| p.to_string_lossy().to_lowercase()).collect()
    };
    let real = |path: &Path| {
        let is_link = fs::symlink_metadata(path).ok()?.is_symlink();
        fs::canonicalize(path).ok().filter(|_| !is_link)
    };
    // The file system is asked only about paths that look alike: the open file may be on a share that does not answer any more, and
    // then the user wants to save elsewhere.
    let is_same = |open: &Path| {
        letters(open) == letters(&picked)
            && real(open).is_some_and(|file| real(&picked) == Some(file))
    };
    match open {
        Some(open) if is_same(open) => open.to_path_buf(),
        _ => picked,
    }
}

fn meta_key(meta: &fs::Metadata) -> String {
    let modified = meta
        .modified()
        .ok()
        .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
        .map_or(0, |d| d.as_nanos());
    format!("{modified}-{}", meta.len())
}

fn content_hash(bytes: &[u8]) -> String {
    let mut hasher = DefaultHasher::new();
    hasher.write(bytes);
    format!("{:016x}-{}", hasher.finish(), bytes.len())
}

/// A diagram file (or a bundled example) as the page gets it.
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct LoadedDiagram {
    pub path: Option<String>,
    pub content: String,
    pub read_only: bool,
    pub example_id: Option<String>,
    /// `None` for the bundled examples, which the page does not watch.
    pub stamp: Option<Stamp>,
}

/// What [`check`] found, compared with the content that the page knows.
#[derive(Debug, Serialize)]
#[serde(tag = "state", rename_all = "camelCase")]
pub enum FileState {
    /// The same content; `stamp` has the metadata of now.
    Same { stamp: Stamp },
    /// Other content.
    Changed { diagram: LoadedDiagram },
    /// No such file: deleted, renamed, or about to be put in place.
    Missing,
    /// There, but not readable as text now: locked, half written, or in another encoding. It has a stamp when at least its
    /// bytes could be read, so that the user can choose to overwrite it.
    Unreadable { error: String, stamp: Option<Stamp> },
}

/// What became of a save.
#[derive(Debug, Serialize)]
#[serde(tag = "state", rename_all = "camelCase")]
pub enum SaveOutcome {
    Saved {
        stamp: Stamp,
        /// Where the content from before went, if it was kept.
        kept: Option<Version>,
    },
    /// The file holds other content than the page knows. Nothing was written.
    Conflict,
    /// The content of the file was to be kept, and could not be. Nothing was written.
    NotKept { error: String },
}

/// The bytes of a file, with the metadata from before they were read: a write in between then looks like a change later
/// instead of going unnoticed.
pub fn read_bytes(path: &Path) -> std::io::Result<(Vec<u8>, fs::Metadata)> {
    let mut file = fs::File::open(path)?;
    let meta = file.metadata()?;
    if meta.len() > MAX_SIZE {
        return Err(std::io::Error::other("the file is larger than 100 MB"));
    }
    let mut bytes = Vec::new();
    file.read_to_end(&mut bytes)?;
    Ok((bytes, meta))
}

fn to_diagram(
    path: &Path,
    bytes: Vec<u8>,
    stamp: Stamp,
    examples_dir: Option<&Path>,
) -> Result<LoadedDiagram, String> {
    let raw = String::from_utf8(bytes)
        .map_err(|_| format!("failed to read {}: it is not UTF-8 text", path.display()))?;
    let content = raw.strip_prefix('\u{feff}').unwrap_or(&raw).to_string();

    let in_examples = examples_dir.is_some_and(|dir| is_path_inside_dir(path, dir));
    let os_readonly = fs::metadata(path).is_ok_and(|m| m.permissions().readonly());

    Ok(LoadedDiagram {
        path: Some(path.to_string_lossy().into_owned()),
        content,
        read_only: in_examples || os_readonly,
        example_id: None,
        stamp: (!in_examples).then_some(stamp),
    })
}

pub fn read(path: &Path, examples_dir: Option<&Path>) -> Result<LoadedDiagram, String> {
    let (bytes, meta) =
        read_bytes(path).map_err(|e| format!("failed to read {}: {e}", path.display()))?;
    let stamp = Stamp::new(&meta, &bytes, link_target(path).as_deref());
    to_diagram(path, bytes, stamp, examples_dir)
}

/// Looks whether the file still holds the content of `seen` (`None`: the page knows none, so whatever is there is new).
///
/// With `trust_meta`, an unchanged modification time and size are enough. The page leaves it off now and then after a
/// change: where modification times are coarse, a second write of the same size right after the first shows in neither. It
/// does so sparingly, because on Windows another program cannot put a new file in the place of one that is being read.
pub fn check(
    path: &Path,
    seen: Option<&Stamp>,
    trust_meta: bool,
    examples_dir: Option<&Path>,
) -> FileState {
    if let Some(seen) = seen.filter(|_| trust_meta) {
        if fs::metadata(path).is_ok_and(|meta| meta_key(&meta) == seen.meta) {
            return FileState::Same {
                stamp: seen.clone(),
            };
        }
    }
    match read_bytes(path) {
        Ok((bytes, meta)) => {
            let stamp = Stamp::new(&meta, &bytes, link_target(path).as_deref());
            if seen.is_some_and(|seen| seen.hash == stamp.hash) {
                return FileState::Same { stamp };
            }
            match to_diagram(path, bytes, stamp.clone(), examples_dir) {
                Ok(diagram) => FileState::Changed { diagram },
                Err(error) => FileState::Unreadable {
                    error,
                    stamp: Some(stamp),
                },
            }
        }
        Err(e) if e.kind() == ErrorKind::NotFound => FileState::Missing,
        Err(e) => FileState::Unreadable {
            error: format!("failed to read {}: {e}", path.display()),
            stamp: None,
        },
    }
}

/// Saves `content`, unless the file holds other content than the page knows (`known`). With `keep`, what the file holds becomes
/// an earlier version first, unless its hash is `kept_hash`: the page has kept the same diagram already, maybe in other words.
///
/// A file that is gone is written again, and one that is there keeps its name. Without `known` the file is replaced whatever
/// it holds: that is what choosing it in the Save As dialog means. A link stays one, and the file behind it is saved, if the
/// page knows that link from reading the file. A link that is new there could lead to any file, so it is replaced, and what
/// is behind it stays where it is.
pub fn save(
    path: &Path,
    content: &str,
    known: Option<&Stamp>,
    keep: bool,
    kept_hash: Option<&str>,
) -> Result<SaveOutcome, String> {
    let known_link = known.and_then(|known| known.link.as_deref());
    let link = link_target(path);
    let is_new_link =
        link.is_some() && link.as_deref().map(Path::to_string_lossy).as_deref() != known_link;
    let keep = keep && !is_new_link;
    let mut kept = None;
    if known.is_some() || keep {
        let unread = |e| format!("failed to read {} before saving: {e}", path.display());
        match read_bytes(path) {
            Ok((bytes, _)) if known.is_some_and(|known| content_hash(&bytes) != known.hash) => {
                return Ok(SaveOutcome::Conflict)
            }
            Ok((bytes, _))
                if keep
                    && bytes != content.as_bytes()
                    && kept_hash != Some(content_hash(&bytes).as_str()) =>
            {
                match versions::keep(path, &bytes, true) {
                    Ok(version) => kept = Some(version),
                    Err(error) => return Ok(SaveOutcome::NotKept { error }),
                }
            }
            Ok(_) => {}
            Err(e) if e.kind() == ErrorKind::NotFound => {}
            Err(e) if known.is_none() => return Ok(SaveOutcome::NotKept { error: unread(e) }),
            Err(e) => return Err(unread(e)),
        }
    }
    let target = link.filter(|_| !is_new_link);
    let own = match &target {
        Some(target) => target.clone(),
        None if is_new_link => path.to_path_buf(),
        None => with_own_name(path),
    };
    let meta = atomic_write(&own, content)?;
    Ok(SaveOutcome::Saved {
        stamp: Stamp::new(&meta, content.as_bytes(), target.as_deref()),
        kept,
    })
}

/// Writes a file that is not there yet. If something has the name already, that is an error, and above all a link is not
/// followed: the folder may have come from somebody else, and the link may lead to a file of the user.
pub fn write_new(path: &Path, content: &[u8]) -> std::io::Result<()> {
    let mut file = fs::OpenOptions::new()
        .write(true)
        .create_new(true)
        .open(path)?;
    let written = file.write_all(content);
    let _ = file.sync_all(); // not every share can do that
    drop(file);
    if written.is_err() {
        let _ = fs::remove_file(path); // half a file is worth nothing
    }
    written
}

/// Writes `content` into a temporary file next to `path` and puts it in the place of `path`. Returns its metadata.
fn atomic_write(path: &Path, content: &str) -> Result<fs::Metadata, String> {
    let file_name = path
        .file_name()
        .and_then(|s| s.to_str())
        .unwrap_or("diagram.pjpdjson");
    // Nobody can guess the name, so nobody can put something there before that stops all saves.
    let random = RandomState::new().build_hasher().finish();
    let tmp_path = path.with_file_name(format!(".{file_name}.pjpd.tmp.{random:016x}"));
    // Taken before the file is in its place, so that it cannot be the metadata of somebody else's later write.
    let meta = write_new(&tmp_path, content.as_bytes())
        .and_then(|()| fs::metadata(&tmp_path))
        .map_err(|e| format!("failed to write temporary file: {e}"))?;

    if let Err(e) = fs::rename(&tmp_path, path) {
        let _ = fs::remove_file(&tmp_path);
        return Err(format!("failed to replace {}: {e}", path.display()));
    }

    Ok(meta)
}

pub fn ensure_writable_target(path: &Path, examples_dir: Option<&Path>) -> Result<(), String> {
    if examples_dir.is_some_and(|dir| is_path_inside_dir(path, dir)) {
        return Err(
            "bundled example files are read-only; please use Save As to save a copy".to_string(),
        );
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testing::{make_link, TempDir};
    use serde_json::json;

    fn save(
        path: &Path,
        content: &str,
        known: Option<&Stamp>,
        keep: bool,
    ) -> Result<SaveOutcome, String> {
        super::save(path, content, known, keep, None)
    }

    fn changed(state: FileState) -> LoadedDiagram {
        match state {
            FileState::Changed { diagram } => diagram,
            other => panic!("expected a change, got {other:?}"),
        }
    }

    fn same(state: FileState) -> Stamp {
        match state {
            FileState::Same { stamp } => stamp,
            other => panic!("expected no change, got {other:?}"),
        }
    }

    fn saved(outcome: SaveOutcome) -> Stamp {
        match outcome {
            SaveOutcome::Saved { stamp, .. } => stamp,
            other => panic!("expected a save, got {other:?}"),
        }
    }

    #[test]
    fn atomic_write_and_examples_readonly_guard() {
        let dir = TempDir::new("guard");
        let examples_dir = dir.path().join("examples");
        fs::create_dir_all(&examples_dir).unwrap();

        let ex_file = examples_dir.join("webapp.pjpdjson");
        fs::write(&ex_file, r#"{"id":"ex","nodes":[]}"#).unwrap();

        // A file inside examples_dir is always read-only, and is not watched.
        let loaded_ex = read(&ex_file, Some(&examples_dir)).unwrap();
        assert!(loaded_ex.read_only);
        assert_eq!(loaded_ex.stamp, None);
        assert!(ensure_writable_target(&ex_file, Some(&examples_dir)).is_err());

        // Reading and atomically saving a regular user file works and replaces content.
        let user_file = dir.path().join("diagram.pjpdjson");
        atomic_write(&user_file, "{\"id\":\"v1\"}\n").unwrap();
        let loaded_user = read(&user_file, Some(&examples_dir)).unwrap();
        assert!(!loaded_user.read_only);
        assert!(loaded_user.stamp.is_some());
        assert_eq!(loaded_user.content, "{\"id\":\"v1\"}\n");

        atomic_write(&user_file, "{\"id\":\"v2\"}\n").unwrap();
        let reloaded = read(&user_file, Some(&examples_dir)).unwrap();
        assert_eq!(reloaded.content, "{\"id\":\"v2\"}\n");

        // Nothing but the two files is left behind.
        assert_eq!(fs::read_dir(dir.path()).unwrap().count(), 2);
    }

    #[test]
    fn a_change_from_outside_is_found_once() {
        let dir = TempDir::new("outside");
        let file = dir.path().join("d.json");
        fs::write(&file, "{\"id\":\"v1\"}").unwrap();
        let v1 = read(&file, None).unwrap().stamp.unwrap();
        for trust_meta in [true, false] {
            assert_eq!(same(check(&file, Some(&v1), trust_meta, None)), v1);
        }

        fs::write(&file, "\u{feff}{\"id\":\"version 2\"}").unwrap();
        let v2 = changed(check(&file, Some(&v1), true, None));
        assert_eq!(v2.content, "{\"id\":\"version 2\"}");
        assert_eq!(v2.path.as_deref(), file.to_str());
        let v2 = v2.stamp.unwrap();
        assert_ne!(v2.hash, v1.hash);
        assert_eq!(same(check(&file, Some(&v2), true, None)), v2);

        // Without a stamp there is nothing to compare with: the content comes back.
        assert_eq!(changed(check(&file, None, true, None)).stamp, Some(v2));
    }

    #[test]
    fn a_touched_file_is_the_same_with_a_new_stamp() {
        let dir = TempDir::new("touched");
        let file = dir.path().join("d.json");
        fs::write(&file, "{}").unwrap();
        let before = read(&file, None).unwrap().stamp.unwrap();
        let later = std::time::SystemTime::now() + std::time::Duration::from_secs(60);
        fs::File::options()
            .write(true)
            .open(&file)
            .unwrap()
            .set_modified(later)
            .unwrap();
        let after = same(check(&file, Some(&before), true, None));
        assert_eq!(after.hash, before.hash);
        assert_ne!(after.meta, before.meta);
    }

    #[test]
    fn a_write_that_metadata_does_not_show_is_found_without_trusting_it() {
        let dir = TempDir::new("coarse");
        let file = dir.path().join("d.json");
        fs::write(&file, "{\"id\":\"a\"}").unwrap();
        let first = read(&file, None).unwrap().stamp.unwrap();
        let modified = fs::metadata(&file).unwrap().modified().unwrap();
        fs::write(&file, "{\"id\":\"b\"}").unwrap();
        let written = fs::File::options().write(true).open(&file).unwrap();
        written.set_modified(modified).unwrap();
        drop(written);

        assert_eq!(same(check(&file, Some(&first), true, None)), first);
        let second = changed(check(&file, Some(&first), false, None));
        assert_eq!(second.content, "{\"id\":\"b\"}");
    }

    #[test]
    fn a_save_of_this_window_is_no_change() {
        let dir = TempDir::new("own_save");
        let file = dir.path().join("d.json");
        fs::write(&file, "{\"id\":\"v1\"}").unwrap();
        let v1 = read(&file, None).unwrap().stamp.unwrap();
        let mine = saved(save(&file, "{\"id\":\"mine\"}", Some(&v1), false).unwrap());
        for trust_meta in [true, false] {
            let now = same(check(&file, Some(&mine), trust_meta, None));
            assert_eq!(now.hash, mine.hash);
        }
        // A page that still knows only v1 would see it as a change.
        assert_eq!(
            changed(check(&file, Some(&v1), true, None)).content,
            "{\"id\":\"mine\"}"
        );
    }

    /// The path can be typed in other letters than the file has, where these do not matter, as on Windows.
    #[test]
    fn a_save_leaves_the_name_of_the_file_as_it_is() {
        let dir = TempDir::new("own_name");
        fs::write(dir.path().join("Orders.json"), "{\"id\":\"v1\"}").unwrap();
        let typed = dir.path().join("orders.json");
        let is_same = typed.exists();
        assert!(is_same || !cfg!(windows));
        let known = read(&typed, None).ok().and_then(|file| file.stamp);
        saved(save(&typed, "{\"id\":\"mine\"}", known.as_ref(), false).unwrap());
        let mut names: Vec<_> = fs::read_dir(dir.path())
            .unwrap()
            .map(|e| e.unwrap().file_name().into_string().unwrap())
            .collect();
        names.sort();
        let both = ["Orders.json", "orders.json"];
        assert_eq!(names, both[..if is_same { 1 } else { 2 }]);
        assert_eq!(read(&typed, None).unwrap().content, "{\"id\":\"mine\"}");
    }

    #[test]
    fn a_dialog_can_give_the_open_file_in_other_words() {
        let dir = TempDir::new("in_words_of");
        let (open, typed) = (
            dir.path().join("Orders.json"),
            dir.path().join("orders.json"),
        );
        let words = |picked: &Path| {
            let path = in_words_of(Some(&open), picked.to_path_buf());
            path.to_str().unwrap().to_string()
        };
        // Neither is there: nothing says that both would be one file.
        assert_eq!(words(&typed), typed.to_str().unwrap());
        fs::write(&open, "{}").unwrap();
        let is_same = typed.exists();
        assert!(is_same || !cfg!(windows));
        let expected = if is_same { &open } else { &typed };
        assert_eq!(words(&typed), expected.to_str().unwrap());
        if !is_same {
            fs::write(&typed, "{}").unwrap();
            assert_eq!(words(&typed), typed.to_str().unwrap());
        }
        #[cfg(windows)]
        {
            let slashes = open.to_str().unwrap().replace('\\', "/");
            assert_eq!(words(Path::new(&slashes)), open.to_str().unwrap());
        }
        let other = dir.path().join("other.json");
        fs::write(&other, "{}").unwrap();
        assert_eq!(words(&other), other.to_str().unwrap());
        assert_eq!(in_words_of(None, typed.clone()), typed);

        // A link and the file behind it are two places to save to.
        let link = dir.path().join("Link.json");
        if make_link(&open, &link) {
            assert_eq!(words(&link), link.to_str().unwrap());
            assert_eq!(in_words_of(Some(&link), open.clone()), open);
        }
    }

    #[test]
    fn a_save_never_overwrites_content_the_page_does_not_know() {
        let dir = TempDir::new("conflict");
        let file = dir.path().join("d.json");
        fs::write(&file, "{\"id\":\"v1\"}").unwrap();
        let v1 = read(&file, None).unwrap().stamp.unwrap();
        fs::write(&file, "{\"id\":\"theirs\"}").unwrap();

        let outcome = save(&file, "{\"id\":\"mine\"}", Some(&v1), false).unwrap();
        assert!(matches!(outcome, SaveOutcome::Conflict), "{outcome:?}");
        assert_eq!(fs::read_to_string(&file).unwrap(), "{\"id\":\"theirs\"}");

        // Once the page knows it (the viewer decided to overwrite it), the save goes through.
        let theirs = changed(check(&file, Some(&v1), true, None)).stamp.unwrap();
        saved(save(&file, "{\"id\":\"mine\"}", Some(&theirs), false).unwrap());
        assert_eq!(fs::read_to_string(&file).unwrap(), "{\"id\":\"mine\"}");

        // Save As over an existing file, and a file that is gone.
        saved(save(&file, "{\"id\":\"as\"}", None, false).unwrap());
        fs::remove_file(&file).unwrap();
        saved(save(&file, "{\"id\":\"again\"}", Some(&theirs), false).unwrap());
        assert_eq!(fs::read_to_string(&file).unwrap(), "{\"id\":\"again\"}");
    }

    /// `File::create` would write through the link, and replace a file anywhere else with the diagram.
    #[test]
    fn a_new_file_never_goes_through_a_link() {
        let dir = TempDir::new("write_new");
        let (other, link) = (dir.path().join("other"), dir.path().join("link"));
        write_new(&other, b"something else").unwrap();
        assert!(write_new(&other, b"mine").is_err());
        if make_link(&other, &link) {
            assert!(write_new(&link, b"mine").is_err());
            assert!(is_link(&link));
        }
        assert_eq!(fs::read_to_string(&other).unwrap(), "something else");
    }

    #[test]
    fn a_save_can_keep_what_the_file_held() {
        let dir = TempDir::new("save_keep");
        let file = dir.path().join("d.json");
        let versions = || versions::list(&file).unwrap().len();
        // Broken as it is: whoever wrote it may want it back.
        let theirs = b"{\"id\": \"theirs\", \xff";
        fs::write(&file, theirs).unwrap();
        let known = match check(&file, None, true, None) {
            FileState::Unreadable { stamp, .. } => stamp.unwrap(),
            other => panic!("{other:?}"),
        };
        let wrong = Stamp {
            hash: "x".into(),
            ..known.clone()
        };
        let outcome = save(&file, "mine", Some(&wrong), true).unwrap();
        assert!(matches!(outcome, SaveOutcome::Conflict), "{outcome:?}");
        assert_eq!(versions(), 0);

        let SaveOutcome::Saved {
            stamp: mine,
            kept: Some(_),
        } = save(&file, "mine", Some(&known), true).unwrap()
        else {
            panic!("the content was not kept");
        };
        let kept = dir.path().join(".pjpd_cache/d.json.1.pjpdjson");
        assert_eq!(fs::read(&kept).unwrap(), theirs);
        assert_eq!(fs::read_to_string(&file).unwrap(), "mine");

        // The same content once more takes nothing away, and neither does a save without `keep`.
        for (content, keep) in [("mine", true), ("mine 2", false)] {
            let outcome = save(&file, content, Some(&mine), keep).unwrap();
            assert!(
                matches!(outcome, SaveOutcome::Saved { kept: None, .. }),
                "{outcome:?}"
            );
        }
        // Nor does one of content that the page has kept already.
        let known = read(&file, None).unwrap().stamp.unwrap();
        let save_kept = |hash: &str| super::save(&file, "mine 3", Some(&known), true, Some(hash));
        assert!(matches!(
            save_kept(&known.hash).unwrap(),
            SaveOutcome::Saved { kept: None, .. }
        ));
        assert_eq!(versions(), 1);
        fs::write(&file, "mine 2").unwrap();
        assert!(matches!(
            save_kept(&mine.hash).unwrap(),
            SaveOutcome::Saved { kept: Some(_), .. }
        ));
        assert_eq!(versions(), 2);
        fs::remove_file(dir.path().join(".pjpd_cache/d.json.2.pjpdjson")).unwrap();

        // The same for a file that is chosen in the Save As dialog, also if it cannot be read.
        fs::write(&file, "chosen").unwrap();
        saved(save(&file, "as", None, true).unwrap());
        assert_eq!(versions(), 2);
        saved(save(&dir.path().join("new.json"), "as", None, true).unwrap());
        assert_eq!(versions::list(&dir.path().join("new.json")).unwrap(), []);
        let outcome = save(dir.path(), "as", None, true).unwrap();
        assert!(
            matches!(outcome, SaveOutcome::NotKept { .. }),
            "{outcome:?}"
        );

        // Where nothing can be kept, nothing is written.
        fs::remove_dir_all(dir.path().join(".pjpd_cache")).unwrap();
        fs::write(dir.path().join(".pjpd_cache"), "a file").unwrap();
        let known = changed(check(&file, None, true, None)).stamp.unwrap();
        for known in [Some(&known), None] {
            match save(&file, "mine 3", known, true).unwrap() {
                SaveOutcome::NotKept { error } => assert!(error.contains(".pjpd_cache"), "{error}"),
                other => panic!("{other:?}"),
            }
        }
        assert_eq!(fs::read_to_string(&file).unwrap(), "as");
    }

    #[test]
    fn missing_and_half_written_files_are_told_apart() {
        let dir = TempDir::new("half");
        let file = dir.path().join("d.json");
        assert!(matches!(check(&file, None, true, None), FileState::Missing));
        assert!(matches!(
            check(&dir.path().join("no/such/d.json"), None, true, None),
            FileState::Missing
        ));
        // Cut in the middle of a character.
        let text = "{\"title\":\"図\"}".as_bytes();
        fs::write(&file, &text[..text.len() - 3]).unwrap();
        let stamp = match check(&file, None, true, None) {
            FileState::Unreadable {
                error,
                stamp: Some(stamp),
            } => {
                assert!(error.contains("not UTF-8"), "{error}");
                stamp
            }
            other => panic!("expected an unreadable file, got {other:?}"),
        };
        assert_eq!(same(check(&file, Some(&stamp), true, None)), stamp);
        // The user can decide to overwrite it.
        saved(save(&file, "{}", Some(&stamp), false).unwrap());
        assert_eq!(fs::read_to_string(&file).unwrap(), "{}");
        // A folder can be opened by nobody, so there is nothing to stamp.
        assert!(matches!(
            check(dir.path(), None, true, None),
            FileState::Unreadable { stamp: None, .. }
        ));
    }

    #[test]
    fn a_huge_file_is_not_read() {
        let dir = TempDir::new("huge");
        let file = dir.path().join("d.json");
        fs::File::create(&file)
            .unwrap()
            .set_len(MAX_SIZE + 1)
            .unwrap();
        match check(&file, None, true, None) {
            FileState::Unreadable { error, stamp: None } => {
                assert!(error.contains("larger than 100 MB"), "{error}");
            }
            other => panic!("{other:?}"),
        }
    }

    fn is_link(path: &Path) -> bool {
        fs::symlink_metadata(path).unwrap().is_symlink()
    }

    #[test]
    fn saving_through_a_link_keeps_the_link() {
        let dir = TempDir::new("link");
        let real = dir.path().join("real.json");
        let link = dir.path().join("link.json");
        fs::write(&real, "{\"id\":\"v1\"}").unwrap();
        if !make_link(&real, &link) {
            return;
        }
        let mut known = read(&link, None).unwrap().stamp.unwrap();
        for content in ["{\"id\":\"v2\"}", "{\"id\":\"v3\"}"] {
            known = saved(save(&link, content, Some(&known), false).unwrap());
            assert_eq!(fs::read_to_string(&real).unwrap(), content);
            assert!(is_link(&link));
            assert_eq!(same(check(&link, Some(&known), false, None)), known);
        }
    }

    #[test]
    fn a_link_that_the_page_does_not_know_is_replaced_and_not_followed() {
        let dir = TempDir::new("new_link");
        let file = dir.path().join("d.json");
        let other = dir.path().join("other.txt");
        fs::write(&file, "{\"id\":\"v1\"}").unwrap();
        fs::write(&other, "something else").unwrap();
        let known = read(&file, None).unwrap().stamp.unwrap();
        let swap = || {
            fs::remove_file(&file).unwrap();
            make_link(&other, &file)
        };
        if !swap() {
            return;
        }
        let there = changed(check(&file, Some(&known), true, None))
            .stamp
            .unwrap();
        // The user chooses to overwrite what is there now, or the file in the Save As dialog.
        let overwrite = Stamp {
            link: known.link,
            ..there
        };
        for known in [Some(&overwrite), None] {
            let stamp = saved(save(&file, "{\"id\":\"mine\"}", known, true).unwrap());
            // What is behind the link stays where it is, so it does not go into the versions of this file.
            assert_eq!(versions::list(&file).unwrap(), []);
            assert_eq!(stamp.link, None);
            assert!(!is_link(&file));
            assert_eq!(fs::read_to_string(&file).unwrap(), "{\"id\":\"mine\"}");
            assert_eq!(fs::read_to_string(&other).unwrap(), "something else");
            assert!(swap());
        }
    }

    /// The shapes that the desktop bridge of `index.html` reads. `scripts/fake-tauri.js` answers in the same shapes, so
    /// change both together.
    #[test]
    fn the_page_gets_these_shapes() {
        let stamp = Stamp {
            meta: "1-2".into(),
            hash: "ab-2".into(),
            link: None,
        };
        let stamp_json = json!({"meta": "1-2", "hash": "ab-2"});
        let linked = Stamp {
            link: Some("real.json".into()),
            ..stamp.clone()
        };
        assert_eq!(
            json_of(&linked),
            json!({"meta": "1-2", "hash": "ab-2", "link": "real.json"})
        );
        for known in [&stamp, &linked] {
            assert_eq!(
                &serde_json::from_value::<Stamp>(json_of(known)).unwrap(),
                known
            );
        }
        let diagram = LoadedDiagram {
            path: Some("d.json".into()),
            content: "{}".into(),
            read_only: false,
            example_id: None,
            stamp: Some(stamp.clone()),
        };
        let diagram_json = json!({"path": "d.json", "content": "{}", "readOnly": false, "exampleId": null, "stamp": stamp_json});
        assert_eq!(json_of(&diagram), diagram_json);
        assert_eq!(
            json_of(&FileState::Same {
                stamp: stamp.clone()
            }),
            json!({"state": "same", "stamp": stamp_json})
        );
        assert_eq!(
            json_of(&FileState::Changed { diagram }),
            json!({"state": "changed", "diagram": diagram_json})
        );
        assert_eq!(json_of(&FileState::Missing), json!({"state": "missing"}));
        assert_eq!(
            json_of(&FileState::Unreadable {
                error: "e".into(),
                stamp: None
            }),
            json!({"state": "unreadable", "error": "e", "stamp": null})
        );
        assert_eq!(
            json_of(&SaveOutcome::Saved { stamp, kept: None }),
            json!({"state": "saved", "stamp": stamp_json, "kept": null})
        );
        assert_eq!(
            json_of(&SaveOutcome::Conflict),
            json!({"state": "conflict"})
        );
        assert_eq!(
            json_of(&SaveOutcome::NotKept { error: "e".into() }),
            json!({"state": "notKept", "error": "e"})
        );
    }

    fn json_of(value: &impl Serialize) -> serde_json::Value {
        serde_json::to_value(value).unwrap()
    }
}
