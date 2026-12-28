//! Earlier versions of a diagram, kept next to it in `.pjpd_cache/`.
//!
//! Where a user and an agent write the same file, one can take away what the other did: the agent writes what it read before
//! the user's last save, or the user saves over what the agent wrote. What is about to go away is kept first, as
//! `<file name>.<number>.pjpdjson`. The numbers count up, and the newest [`LIMIT`] of each diagram stay.
//!
//! The folder is next to the diagram, not with the data of the app, so that it goes away together with a git worktree. A
//! `.gitignore` in it keeps it out of git, without any setting of the user. If the diagram is opened through a link, the
//! folder is next to the file behind it, so that nothing of that file gets into the folder with the link.
//!
//! A diagram may come from somebody else, and its folder with it. So links are never followed here, neither the folder nor
//! anything in it, and only plain files whose name is exactly that of a version of this diagram are read or removed. (Where
//! the letters of a name do not matter to the file system, they do not matter here either.)

use std::collections::BTreeSet;
use std::fs;
use std::io::{self, ErrorKind};
use std::path::{Path, PathBuf};
use std::time::UNIX_EPOCH;

use serde::Serialize;

use crate::disk::{link_target, read_bytes, with_own_name, write_new};

const FOLDER: &str = ".pjpd_cache";
const EXTENSION: &str = ".pjpdjson";

/// How many versions of a diagram stay.
const LIMIT: usize = 10;

/// A version as the page gets it.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Version {
    number: u32,
    /// When it was kept, in milliseconds since 1970.
    time: u64,
}

/// Keeps `content` as the newest version of `diagram`. If an older one holds the same, that one goes.
///
/// Without `new_folder`, it is an error if the folder is not there yet (see `GONE_MS` in `index.html`).
pub fn keep(diagram: &Path, content: &[u8], new_folder: bool) -> Result<Version, String> {
    let place = Place::of(diagram)?;
    place
        .keep(content, new_folder)
        .map_err(|e| format!("failed to write to {}: {e}", place.folder.display()))
}

/// The versions of `diagram`, from new to old.
pub fn list(diagram: &Path) -> Result<Vec<Version>, String> {
    let place = Place::of(diagram)?;
    place
        .list()
        .map_err(|e| format!("failed to read {}: {e}", place.folder.display()))
}

/// The text of a version.
pub fn read(diagram: &Path, number: u32) -> Result<String, String> {
    let place = Place::of(diagram)?;
    place
        .read(number)
        .map_err(|e| format!("failed to read {}: {e}", place.file(number).display()))
}

/// Where the versions of one diagram are.
struct Place {
    folder: PathBuf,
    /// The whole file name of the diagram, so that the versions of `a.json`, `a.pjpd.json` and `a.pjpdjson` stay apart.
    name: String,
}

impl Place {
    fn of(diagram: &Path) -> Result<Self, String> {
        let unusable = || format!("{} has no versions", diagram.display());
        let path = if fs::symlink_metadata(diagram).is_ok_and(|meta| meta.is_symlink()) {
            // If the file behind it is gone, what was in that one must not go next to the link either.
            link_target(diagram)
                .ok_or_else(|| format!("{} leads to a file that is gone", diagram.display()))?
        } else {
            with_own_name(&std::path::absolute(diagram).map_err(|_| unusable())?)
        };
        let parent = path.parent().ok_or_else(unusable)?;
        let name = path.file_name().and_then(|name| name.to_str());
        // A version can be opened like any diagram. What is kept of it then goes next to it: the folders do not nest.
        let is_folder = parent
            .file_name()
            .is_some_and(|parent| parent.eq_ignore_ascii_case(FOLDER));
        Ok(Self {
            folder: if is_folder {
                parent.to_path_buf()
            } else {
                parent.join(FOLDER)
            },
            name: name.ok_or_else(unusable)?.to_string(),
        })
    }

    fn file_name(&self, number: u32) -> String {
        format!("{}.{number}{EXTENSION}", self.name)
    }

    fn file(&self, number: u32) -> PathBuf {
        self.folder.join(self.file_name(number))
    }

    /// The number of the version with this file name, in any letters. A name that this app would not write is not taken for one.
    fn number_of(&self, file: &str) -> Option<u32> {
        let file = file.to_lowercase();
        let digits = file
            .strip_prefix(&self.name.to_lowercase())?
            .strip_prefix('.')?
            .strip_suffix(EXTENSION)?;
        let number: u32 = digits.parse().ok()?;
        (number.to_string() == digits).then_some(number)
    }

    /// Whether the folder is there. It is an error if something else is in its place, above all a link.
    fn has_folder(&self) -> io::Result<bool> {
        match fs::symlink_metadata(&self.folder) {
            Ok(meta) if meta.is_dir() => Ok(true),
            Ok(_) => Err(io::Error::other("it is not a folder")),
            Err(e) if e.kind() == ErrorKind::NotFound => Ok(false),
            Err(e) => Err(e),
        }
    }

    fn make_folder(&self) -> io::Result<()> {
        if !self.has_folder()? {
            if let Err(e) = fs::create_dir(&self.folder) {
                // Another window may have been faster.
                if e.kind() != ErrorKind::AlreadyExists || !self.has_folder()? {
                    return Err(e);
                }
            }
        }
        Ok(())
    }

    /// Makes git ignore all that is in the folder: `*` covers the `.gitignore` itself, too.
    fn keep_out_of_git(&self) -> io::Result<()> {
        let ignore = self.folder.join(".gitignore");
        match write_new(&ignore, b"*\n") {
            // One that is there stays as it is, whatever it is.
            Err(_) if fs::symlink_metadata(&ignore).is_ok() => Ok(()),
            written => written,
        }
    }

    /// The numbers of the versions, from old to new, and the highest number in use. That one may belong to something that has
    /// the name of a version and is none, like a link.
    fn numbers(&self) -> io::Result<(Vec<u32>, u32)> {
        let (mut numbers, mut highest) = (BTreeSet::new(), 0);
        for entry in fs::read_dir(&self.folder)? {
            let entry = entry?;
            let name = entry.file_name();
            let Some(number) = name.to_str().and_then(|f| self.number_of(f)) else {
                continue;
            };
            let is_file = if name == *self.file_name(number) {
                entry.file_type()?.is_file()
            } else {
                // The diagram may have been opened by its name in other letters before. Where letters matter, this is another file.
                match fs::symlink_metadata(self.file(number)) {
                    Ok(meta) => meta.is_file(),
                    Err(_) => continue,
                }
            };
            highest = highest.max(number);
            if is_file {
                numbers.insert(number);
            }
        }
        Ok((numbers.into_iter().collect(), highest))
    }

    fn version(&self, number: u32) -> io::Result<Version> {
        let kept = fs::symlink_metadata(self.file(number))?.modified()?;
        let time = kept.duration_since(UNIX_EPOCH).unwrap_or_default();
        Ok(Version {
            number,
            time: u64::try_from(time.as_millis()).unwrap_or(u64::MAX),
        })
    }

    fn holds(&self, number: u32, content: &[u8]) -> bool {
        let file = self.file(number);
        fs::symlink_metadata(&file)
            .is_ok_and(|meta| meta.is_file() && meta.len() == content.len() as u64)
            && fs::read(&file).is_ok_and(|bytes| bytes == content)
    }

    fn keep(&self, content: &[u8], new_folder: bool) -> io::Result<Version> {
        if new_folder {
            self.make_folder()?;
        } else if !self.has_folder()? {
            return Err(io::Error::other("the diagram is gone"));
        }
        self.keep_out_of_git()?;
        let (numbers, mut number) = self.numbers()?;
        let same = numbers.iter().rev().find(|n| self.holds(**n, content));
        if let Some(newest) = same.filter(|same| Some(*same) == numbers.last()) {
            return self.version(*newest);
        }
        loop {
            number = number
                .checked_add(1)
                .ok_or_else(|| io::Error::other("there is no higher number"))?;
            match write_new(&self.file(number), content) {
                Err(e) if e.kind() == ErrorKind::AlreadyExists => {} // another window was faster
                written => break written?,
            }
        }
        let version = self.version(number)?;
        // At its old number it could be the next to go.
        if let Some(same) = same {
            let _ = fs::remove_file(self.file(*same));
        }
        let (numbers, _) = self.numbers()?;
        for old in numbers.iter().rev().skip(LIMIT) {
            // One that cannot be removed now goes with the next.
            let _ = fs::remove_file(self.file(*old));
        }
        Ok(version)
    }

    fn list(&self) -> io::Result<Vec<Version>> {
        if !self.has_folder()? {
            return Ok(Vec::new());
        }
        let (numbers, _) = self.numbers()?;
        // Another window may just have removed one. And whoever sent the folder may have put in any number of them.
        let there = numbers.iter().rev().filter_map(|n| self.version(*n).ok());
        Ok(there.take(LIMIT).collect())
    }

    fn read(&self, number: u32) -> io::Result<String> {
        let file = self.file(number);
        if !self.has_folder()? || !fs::symlink_metadata(&file)?.is_file() {
            return Err(io::Error::other("it is not a file"));
        }
        let (bytes, _) = read_bytes(&file)?;
        let text =
            String::from_utf8(bytes).map_err(|_| io::Error::other("it is not UTF-8 text"))?;
        Ok(text.strip_prefix('\u{feff}').unwrap_or(&text).to_string())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testing::{make_folder_link, make_link, TempDir};
    use serde_json::json;
    use std::collections::BTreeSet;
    use std::process::Command;

    fn keep(diagram: &Path, content: &[u8]) -> Result<Version, String> {
        super::keep(diagram, content, true)
    }

    fn numbers(diagram: &Path) -> Vec<u32> {
        let versions = list(diagram).unwrap();
        versions.iter().map(|version| version.number).collect()
    }

    fn names_in(folder: &Path) -> BTreeSet<String> {
        let entries = fs::read_dir(folder).unwrap();
        entries
            .map(|e| e.unwrap().file_name().into_string().unwrap())
            .collect()
    }

    #[test]
    fn the_numbers_count_up_and_the_newest_ten_stay() {
        let dir = TempDir::new("versions");
        let diagram = dir.path().join("図 1.pjpdjson");
        assert_eq!(list(&diagram).unwrap(), []);
        assert_eq!(names_in(dir.path()).len(), 0, "looking makes no folder");

        for n in 1..=12 {
            assert_eq!(
                keep(&diagram, format!("v{n}").as_bytes()).unwrap().number,
                n
            );
        }
        assert_eq!(numbers(&diagram), (3..=12).rev().collect::<Vec<_>>());
        assert_eq!(read(&diagram, 12).unwrap(), "v12");
        assert_eq!(read(&diagram, 3).unwrap(), "v3");
        assert!(read(&diagram, 2).is_err());
        let folder = dir.path().join(".pjpd_cache");
        assert!(folder.join("図 1.pjpdjson.12.pjpdjson").is_file());
        assert_eq!(names_in(&folder).len(), 11);
        assert_eq!(
            fs::read_to_string(folder.join(".gitignore")).unwrap(),
            "*\n"
        );
        // The user may delete all of it at any time.
        fs::remove_dir_all(&folder).unwrap();
        assert_eq!(keep(&diagram, b"again").unwrap().number, 1);
    }

    #[test]
    fn a_folder_is_made_only_on_request() {
        let dir = TempDir::new("versions_no_folder");
        let diagram = dir.path().join("a.json");
        let error = super::keep(&diagram, b"one", false).unwrap_err();
        assert!(error.contains("the diagram is gone"), "{error}");
        assert_eq!(names_in(dir.path()).len(), 0);
        keep(&diagram, b"one").unwrap();
        let ignore = dir.path().join(".pjpd_cache/.gitignore");
        fs::remove_file(&ignore).unwrap();
        assert_eq!(super::keep(&diagram, b"two", false).unwrap().number, 2);
        assert_eq!(fs::read_to_string(&ignore).unwrap(), "*\n");
    }

    #[test]
    fn the_same_content_is_kept_once() {
        let dir = TempDir::new("versions_same");
        let diagram = dir.path().join("d.json");
        for content in ["one", "two", "three"] {
            keep(&diagram, content.as_bytes()).unwrap();
        }
        assert_eq!(keep(&diagram, b"three").unwrap().number, 3);
        assert_eq!(keep(&diagram, b"eerht").unwrap().number, 4);
        assert_eq!(numbers(&diagram), [4, 3, 2, 1]);
        // An older one moves up: left where it was, it would go first although it is wanted now.
        assert_eq!(keep(&diagram, b"one").unwrap().number, 5);
        assert_eq!(numbers(&diagram), [5, 4, 3, 2]);
        assert_eq!(read(&diagram, 5).unwrap(), "one");
    }

    #[test]
    fn a_folder_full_of_versions_is_no_burden() {
        let dir = TempDir::new("versions_many");
        let diagram = dir.path().join("a.json");
        fs::create_dir(dir.path().join(".pjpd_cache")).unwrap();
        for n in 1..=300 {
            let file = dir.path().join(format!(".pjpd_cache/a.json.{n}.pjpdjson"));
            fs::write(file, "{}").unwrap();
        }
        assert_eq!(numbers(&diagram), (291..=300).rev().collect::<Vec<_>>());
        keep(&diagram, b"mine").unwrap();
        assert_eq!(names_in(&dir.path().join(".pjpd_cache")).len(), 11);
    }

    /// The names are chosen so that a careless comparison would take the versions of one for those of another.
    #[test]
    fn the_versions_of_diagrams_next_to_each_other_stay_apart() {
        let dir = TempDir::new("versions_apart");
        let names = [
            "a",
            "a.json",
            "a.pjpd.json",
            "a.pjpdjson",
            "a.1.pjpdjson",
            "a.json.1",
            "a.json.1.pjpdjson",
            "aXjson",
            "b.a.json",
        ];
        let all: Vec<_> = names.iter().map(|name| dir.path().join(name)).collect();
        for diagram in &all {
            for n in 1..=11 {
                keep(diagram, format!("{} {n}", diagram.display()).as_bytes()).unwrap();
            }
        }
        for diagram in &all {
            assert_eq!(numbers(diagram), (2..=11).rev().collect::<Vec<_>>());
            assert_eq!(
                read(diagram, 11).unwrap(),
                format!("{} 11", diagram.display())
            );
        }
    }

    #[test]
    fn nothing_else_in_the_folder_is_touched() {
        let dir = TempDir::new("versions_others");
        let diagram = dir.path().join("a.json");
        let folder = dir.path().join(".pjpd_cache");
        fs::create_dir_all(folder.join("a.json.3.pjpdjson")).unwrap(); // a folder with the name of a version
        let others = [
            "notes.txt",
            ".gitignore",
            "a.json",
            "a.json.pjpdjson",
            "a.json..pjpdjson",
            "a.json.x.pjpdjson",
            "a.json.0099.pjpdjson",
            "a.json.+1.pjpdjson",
            "a.json.-1.pjpdjson",
            "a.json. 1.pjpdjson",
            "a.json.1.pjpdjson.bak",
            "a.json.99999999999.pjpdjson",
            "A.json.1.json",
            "b.json.1.pjpdjson",
        ];
        for name in others {
            fs::write(folder.join(name), name).unwrap();
        }
        // The folder at 3 has a number that is in use.
        for n in 4..=20 {
            assert_eq!(keep(&diagram, format!("{n}").as_bytes()).unwrap().number, n);
        }
        assert_eq!(numbers(&diagram), (11..=20).rev().collect::<Vec<_>>());
        for name in others {
            assert_eq!(fs::read_to_string(folder.join(name)).unwrap(), name);
        }
        assert!(folder.join("a.json.3.pjpdjson").is_dir());
        assert!(read(&diagram, 3).is_err());
    }

    #[test]
    fn a_version_that_is_opened_itself_has_its_versions_next_to_it() {
        let dir = TempDir::new("versions_nested");
        let diagram = dir.path().join("a.json");
        keep(&diagram, b"one").unwrap();
        let folder = dir.path().join(".pjpd_cache");
        let version = folder.join("a.json.1.pjpdjson");
        keep(&version, b"of the version").unwrap();
        assert_eq!(
            names_in(&folder),
            [
                ".gitignore",
                "a.json.1.pjpdjson",
                "a.json.1.pjpdjson.1.pjpdjson"
            ]
            .map(String::from)
            .into()
        );
        assert_eq!((numbers(&diagram), numbers(&version)), (vec![1], vec![1]));
    }

    #[test]
    fn a_diagram_behind_a_link_has_its_versions_next_to_itself() {
        let dir = TempDir::new("versions_behind_link");
        let (theirs, private) = (dir.path().join("theirs"), dir.path().join("private"));
        for folder in [&theirs, &private] {
            fs::create_dir(folder).unwrap();
        }
        let (file, link) = (private.join("plan.json"), theirs.join("plan.json"));
        fs::write(&file, "{}").unwrap();
        if !make_link(&file, &link) {
            return;
        }
        keep(&link, b"private").unwrap();
        assert_eq!(names_in(&theirs), ["plan.json".to_string()].into());
        assert_eq!((numbers(&link), numbers(&file)), (vec![1], vec![1]));
        assert_eq!(read(&link, 1).unwrap(), "private");
        // Also when that one is gone.
        fs::remove_file(&file).unwrap();
        for error in [
            keep(&link, b"private, too").unwrap_err(),
            list(&link).unwrap_err(),
        ] {
            assert!(error.contains("leads to a file that is gone"), "{error}");
        }
        assert_eq!(names_in(&theirs), ["plan.json".to_string()].into());
        assert_eq!(numbers(&file), [1]);
    }

    /// Where the letters of a name do not matter, as on Windows, a path can be typed in others than the file has.
    #[test]
    fn the_versions_are_found_by_the_name_in_other_letters() {
        let dir = TempDir::new("versions_letters");
        let (file, typed) = (
            dir.path().join("Orders.json"),
            dir.path().join("orders.json"),
        );
        // Kept while the file is gone, under the name as it was typed.
        keep(&typed, b"one").unwrap();
        fs::write(&file, "{}").unwrap();
        let is_same = typed.exists();
        assert!(is_same || !cfg!(windows));
        // Once it is there, they get the name that it has on disk.
        keep(&typed, b"two").unwrap();
        let folder = dir.path().join(".pjpd_cache");
        assert_eq!(
            names_in(&folder).contains("Orders.json.2.pjpdjson"),
            is_same
        );
        assert_eq!(numbers(&typed), [2, 1]);
        assert_eq!(
            numbers(&file),
            numbers(&typed)[..if is_same { 2 } else { 0 }]
        );
        // Both count, or stay apart.
        for n in 1..=10 {
            let version = keep(&file, format!("{n}").as_bytes()).unwrap();
            assert_eq!(version.number, if is_same { n + 2 } else { n });
        }
        assert_eq!(numbers(&typed).len(), if is_same { 10 } else { 2 });
        assert_eq!(names_in(&folder).len(), if is_same { 11 } else { 13 });
    }

    #[test]
    fn a_link_in_the_place_of_the_folder_is_not_followed() {
        let dir = TempDir::new("versions_link");
        let (diagram, elsewhere) = (dir.path().join("a.json"), dir.path().join("elsewhere"));
        fs::create_dir(&elsewhere).unwrap();
        fs::write(elsewhere.join("a.json.1.pjpdjson"), "theirs").unwrap();
        make_folder_link(&elsewhere, &dir.path().join(".pjpd_cache"));

        let error = keep(&diagram, b"mine").unwrap_err();
        assert!(error.contains("it is not a folder"), "{error}");
        assert!(list(&diagram).is_err());
        assert!(read(&diagram, 1).is_err());
        assert_eq!(
            names_in(&elsewhere),
            ["a.json.1.pjpdjson".to_string()].into()
        );
        assert_eq!(
            fs::read_to_string(elsewhere.join("a.json.1.pjpdjson")).unwrap(),
            "theirs"
        );
    }

    #[test]
    fn links_in_the_folder_are_not_followed() {
        let dir = TempDir::new("versions_links");
        let diagram = dir.path().join("a.json");
        let folder = dir.path().join(".pjpd_cache");
        let (secret, nowhere) = (dir.path().join("secret"), dir.path().join("nowhere"));
        fs::create_dir(&folder).unwrap();
        fs::write(&secret, "secret").unwrap();
        // Without the right to make links there is nothing to test (Windows).
        if !make_link(&secret, &folder.join("a.json.1.pjpdjson")) {
            return;
        }
        assert!(make_link(&nowhere, &folder.join("a.json.2.pjpdjson")));
        assert!(make_link(&nowhere, &folder.join(".gitignore")));

        // Their numbers are in use, but they are no versions.
        assert_eq!(numbers(&diagram), [0; 0]);
        assert!(read(&diagram, 1).is_err());
        for n in 3..=14 {
            assert_eq!(keep(&diagram, format!("{n}").as_bytes()).unwrap().number, n);
        }
        assert_eq!(keep(&diagram, b"secret").unwrap().number, 15);
        assert_eq!(fs::read_to_string(&secret).unwrap(), "secret");
        assert!(!nowhere.exists());
        for name in ["a.json.1.pjpdjson", "a.json.2.pjpdjson", ".gitignore"] {
            let there = fs::symlink_metadata(folder.join(name)).unwrap();
            assert!(there.is_symlink(), "{name}");
        }
    }

    #[test]
    fn what_cannot_be_kept_is_an_error() {
        let dir = TempDir::new("versions_fail");
        let diagram = dir.path().join("a.json");
        fs::write(dir.path().join(".pjpd_cache"), "a file").unwrap();
        for error in [
            keep(&diagram, b"one").unwrap_err(),
            list(&diagram).unwrap_err(),
        ] {
            assert!(error.contains(".pjpd_cache"), "{error}");
        }
        assert_eq!(
            fs::read_to_string(dir.path().join(".pjpd_cache")).unwrap(),
            "a file"
        );
        // A diagram whose folder is gone, one whose name leaves no room for more, and numbers that have come to an end.
        assert!(keep(&dir.path().join("no/such/a.json"), b"one").is_err());
        fs::remove_file(dir.path().join(".pjpd_cache")).unwrap();
        assert!(keep(&dir.path().join("x".repeat(250)), b"one").is_err());
        fs::write(
            dir.path().join(".pjpd_cache/a.json.4294967295.pjpdjson"),
            "the last",
        )
        .unwrap();
        assert!(keep(&diagram, b"one").is_err());
        assert_eq!(numbers(&diagram), [u32::MAX]);
    }

    /// The folder must neither get into a commit nor stop `git worktree remove`, and has to go away with the worktree.
    #[test]
    fn git_leaves_the_folder_out_and_removes_it_with_the_worktree() {
        let dir = TempDir::new("versions_git");
        let config = dir.path().join("no-config");
        fs::write(&config, "").unwrap();
        let git = |folder: &Path, args: &[&str]| {
            let mut git = Command::new("git");
            git.current_dir(folder)
                .env("GIT_CONFIG_GLOBAL", &config)
                .env("GIT_CONFIG_NOSYSTEM", "1");
            for name in ["GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"] {
                git.env_remove(name);
            }
            let out = git
                .args(["-c", "user.name=test", "-c", "user.email=test@example.com"])
                .args(args)
                .output()
                .unwrap();
            let said = String::from_utf8_lossy(&[out.stdout, out.stderr].concat()).into_owned();
            (out.status.success(), said)
        };
        if let Err(e) = Command::new("git").arg("--version").output() {
            assert!(std::env::var_os("CI").is_none(), "no git: {e}");
            eprintln!("skipped: no git ({e})");
            return;
        }
        let repo = dir.path().join("repo");
        fs::create_dir_all(repo.join("docs")).unwrap();
        fs::write(repo.join("docs/a.json"), "{}").unwrap();
        for args in [
            &["init", "-q"][..],
            &["add", "."],
            &["commit", "-q", "-m", "first"],
        ] {
            let (done, said) = git(&repo, args);
            assert!(done, "{said}");
        }
        for (name, ignored) in [("kept", true), ("control", false)] {
            let tree = dir.path().join(name);
            let (done, said) = git(&repo, &["worktree", "add", "-q", tree.to_str().unwrap()]);
            assert!(done, "{said}");
            keep(&tree.join("docs/a.json"), b"one").unwrap();
            let folder = tree.join("docs/.pjpd_cache");
            if !ignored {
                fs::remove_file(folder.join(".gitignore")).unwrap();
            }
            let (_, status) = git(&tree, &["status", "--porcelain"]);
            let (removed, said) = git(&repo, &["worktree", "remove", tree.to_str().unwrap()]);
            // Without the .gitignore, git names the folder and refuses.
            assert_eq!(status.is_empty(), ignored, "{status}");
            assert_eq!(removed, ignored, "{said}");
            assert_eq!(tree.exists(), !ignored);
        }
    }

    /// The shapes that the desktop bridge of `index.html` reads (`scripts/fake-tauri.js` answers in them too).
    #[test]
    fn the_page_gets_the_number_and_the_time_of_a_version() {
        let version = Version { number: 3, time: 5 };
        assert_eq!(
            serde_json::to_value(version).unwrap(),
            json!({"number": 3, "time": 5})
        );
        let dir = TempDir::new("versions_time");
        let before = std::time::SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .unwrap()
            .as_millis();
        let time = u128::from(keep(&dir.path().join("a.json"), b"one").unwrap().time);
        assert!(
            time.abs_diff(before) < 60_000,
            "{time} is not close to {before}"
        );
    }
}
