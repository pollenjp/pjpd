# pJPD Desktop App: Follow the Open File

## Goal

A coding agent writes a diagram file while the user looks at it in `pjpd-app`. The window has to show what the agent wrote, without being opened again and without losing the place the user is looking at. Before this change the window did not notice, and its next save silently overwrote the agent's work.

## Design

- **The file path is the address.** Nobody talks to the window: whoever changes the file only writes the file, and every window (one per file) looks after its own. No window ID, port or IPC between processes.
- **Polling, not a file watcher.** The page asks for `check_diagram_file` about every 500 ms after the last answer. Change notifications are unreliable on network shares and `\\wsl.localhost`, and would need another crate. The check compares modification time and size, and reads the file only when they differ.
- **Stamps.** Reading and saving return a stamp (modification time and size, plus a hash of the content), which the page hands back. The hash decides: a window never takes its own save for a change, and a file that was only touched is no change. After a change the content is read twice more although the modification time did not move, at the next check and after 3 seconds, because a second write of the same size within one tick of the file system's clock would otherwise stay unseen.
- **Without unsaved edits**, the page loads the change with `loadDocument(…, {reload: true})`, which keeps the zoom, position, layer view, step, selection, open description and focused field. The reload is one step of the undo history. That step holds the whole diagram (kinds, title, diff baseline), not only its state: a state put back into the wrong kinds could not be saved. A field that is being edited is left before the diagram is replaced. Browsers report typed text only when a field goes away, and the old text would land in the new diagram without a trace.
- **With unsaved edits**, a bar asks: load the change, or keep the edits. Keeping them makes the change known, so that the next save may overwrite it, and the window stays "unsaved" until then.
- **When the change takes back saved edits**, a bar asks as well, and what a load or a save would take away is kept first: see `2026-12-28-desktop-diagram-versions-design.md`.
- **Saves are guarded where they write.** `save_diagram_file` gets the stamp of the content the page knows, reads the file again and answers `conflict` when it holds anything else. The page then shows the same bar. This also covers a change that is younger than the last poll. The Save As dialog only chooses a path, and the page writes the file afterwards with what is on screen by then, so nothing waits for the dialog. Saves to one file go one after the other, so that the later one takes along what was edited during the earlier one. A Save As does not wait for a save to another file, which may hang on a share that is gone.
- **Links.** A save goes to the file behind a symbolic link, but only if the page has read the file through that link (the stamp tells). A link that has taken the place of the file since then could lead to any file, so it is replaced.
- **Unreadable files are normal.** Agents often write in place, so a check can find half a file. The page validates the content before it touches the diagram on screen, keeps that diagram, and reports only what stays unreadable for 3 seconds, with the reason. The next good version is loaded as usual. A file that cannot be read at the start, or is not there yet, is watched too, and opens once it can. The bar says so at once, because the sample on screen could be taken for it. It takes the same way as a change: edits that were made before it came are asked about.
- **No interruptions.** While something is pressed or dragged, or a dialog is open, a change waits for the next check.
- **Not watched:** the bundled samples, which have no stamp.

## Alternatives Considered

- **`notify` (a file watcher crate):** immediate, but silent or unreliable on the network locations above, so polling would be needed anyway.
- **A Rust thread that emits events:** keeps the same state (path, stamp, unsaved edits) on both sides of the bridge and needs a lock. With the page asking, the state lives in one place.
- **Merging the change with unsaved edits:** much more than a choice, and a wrong merge is worse than a question.

## Known Limits

- Between the check and the replacement of the file in `save_diagram_file` there is a moment in which another process can write. Closing it needs a lock that other programs would have to respect.
- On Windows, a program cannot put a new file in the place of one that is being read at that moment. A check that reads the content can make such a replacement fail, for well under a millisecond each time. That is why the content is read so rarely.
- A window whose file is on `\\wsl.localhost` keeps asking for it, which can start a stopped WSL distribution again.

## Tests

- `disk.rs`: stamps, own saves, conflicts, links, missing and half-written files, and the shapes of the answers.
- `go tool test`: the suites `desktopReload`, `desktopConflict`, `desktopWaits`, `desktopLater`, `desktopSlow` and `desktopSlowSave` run the page against `scripts/fake-tauri.js`, a stand-in for the app.
- `webview_tests.rs` (`cargo test`, Windows): the real page and commands with a real file, in a WebView2 window that is never shown.
