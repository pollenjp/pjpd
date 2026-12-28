# pJPD Desktop App: Earlier Versions, and Edits That Come Undone

## Goal

A user and a coding agent write the same diagram file. The window follows the file (`2026-12-27-desktop-file-reload-design.md`), and each of the two can take away what the other did:

1. The user sends a message, and the agent reads the file.
2. The user goes on editing and saves.
3. The agent writes the file from what it read at 1.
4. The window has no unsaved edits, so it loads the file without a word. The edits of 2 are gone from the file and from the screen, and `Ctrl+Z` brings them back only until the window is closed.

The other way round, a user who keeps the own edits and saves them removes what the agent wrote, with no way back.

So the window has to notice 4 and ask, and nothing that a load or a save takes away may be gone for good.

## Noticing That Saved Edits Come Undone

The window keeps what it needs to tell an old value from a new one. A diagram is a map from places to values: an item (a node, an edge, a group, a layer, a step, a kind) being there, and each of its fields. With every save of the user, each place that changed remembers the value that it had in the file before (`before` in `index.html`).

**A change from outside takes an edit back when such a place holds one of these earlier values again.** Then the window does not load it, names the items in a bar and asks. Everything else is loaded as before, because a question with every change would only be in the way.

- **Field by field, not item by item.** An agent that works from an old text often changes another field of the same node. As a whole, the node is then new, although the name in it is the old one.
- **Another new value** in the place of the edit is no reason to ask. The agent may have seen the edit and changed it.
- **An edit stays in mind as long as it is in the file.** The last message is not where the memory starts: sending one saves the edits, so in "send, edit, send" the edit comes before the second message, and an agent that is still at work on the first one takes it back. Nor does a small change from outside end it. Many tools change a line without reading the rest, and the agent may write the whole file from an old text afterwards.
- **It is settled when an answer comes with the edit in it:** a change from outside that still has the edit, after a message that went out with it. Then the agent has seen the edit, and what it does with it later is no reason to ask.
- **Places on the canvas are edits like any other**, and so are widths and heights. A diagram without positions, which the app lays out itself, has lost the ones that the user gave it, so it counts as well.
- **An item that is gone or back:** one that the user added and that is missing, and one that the user deleted and that is there again. If the agent deletes an item in which the user had edited something, that is a change like any other.
- **What the user has refused is an old value as well.** "Keep my edits" and Save As onto the file replace a change from outside. If the agent writes the same again, it takes that choice back. This goes for everything that was refused since the last save, and a change that was refused is no new question when only its form changes.
- **Another id is no reason to ask.** Agents like to replace the ids that the editor gives to new items. An item that is new in the change, with the name or in the place of the missing one, is that one (`idsOf` in `index.html`), and is compared field by field under its new id. When such a change is loaded, the edits go along to the new ids. Having no name is no sign of that, and neither is a place that the app has chosen.
- **An old text can have new ids, too.** So the name and the place from before an edit count as well. An item that the user has deleted is back if there is a new one with both its name and its place. One of them alone is no sign: somebody may have added something of that name again.
- **Only what the user did is an edit.** With the first new shape of a kind, the app also writes its other kinds into the file, with its own names and colors, and an agent may drop them again. A place in a layer that the change does not have is no loss of its own.
- **An edge is found by its ends.** Many have no id of their own, and agents add ids or leave them out. The bends of an edge follow the nodes at its ends: when one of these has moved, other bends say nothing.

With unsaved edits the window asks anyway, about these, and names the saved ones that come undone as well. The question goes away when the user comes to what the file holds, for example with `Ctrl+Z`.

## Keeping Versions

- **Where:** `.pjpd_cache/<file name>.<number>.pjpdjson` next to the diagram. The folder goes away with a git worktree that is removed, which one with the data of the app would not. The whole file name is in it, so that `a.json`, `a.pjpd.json` and `a.pjpdjson` stay apart. It is the name that the file has on disk, because Windows also opens a file by its name in other letters. If the diagram is opened through a link, the folder is next to the file behind the link.
- **What and when:**
  - What the file held last, if edits of the user were in it and are lost: when the window asks about a change that is without some of them, or an open dialog holds that change up, and when the file stays unreadable or is gone. It must not go away with the window while nobody answers, nor when the window goes on to another diagram, so that is another moment when it is kept. The diagram on screen is no substitute: after `Ctrl+Z`, or with an earlier version there, it is another one. For the same reason the last content is kept before such a diagram goes into the file or makes room for a change. However often this happens, it takes one place, so a question that stays open does not fill them.
  - While the file is unreadable or gone, one version with all the edits of the user is enough. An agent that works in steps can break the file for some seconds in each of them, and would fill all the places with its own versions.
  - The diagram on screen, unsaved edits included, right before a change from outside replaces it. Without a question, this only happens if something in it may be the user's, that is, if it differs from what last came from outside. Otherwise an agent that writes ten times would fill all the places with its own versions.
  - The diagram as it was opened, once, before the first change from outside replaces it. It may be the user's work of another day, and the window cannot tell. So until that change comes, all of it counts as the user's in the two rules above. Another form of the same diagram is no change. The app says nothing about this copy, because there is no edit at stake that it knows of. If it cannot be made, the change is loaded all the same, and the bar that reports the change says why.
  - What the file holds, right before a save replaces it, if the diagram on screen did not come out of it: the user chose to keep the own edits, took a loaded change back with `Ctrl+Z`, saves an earlier version, or replaces another file with Save As. The app writes the bytes as they are, even if they are no diagram. If the window has just kept the same content (see above), once is enough.
- **Ten per diagram.** The numbers count up, and the oldest go. A version that was kept under the name in other letters counts as well, where the file system says that it is the same name. The same content is not kept twice: an older version that holds it gets a new number, because at the old one it could be the next to go. That goes by the bytes, but one diagram can be written in many ways. So one that says the same as the diagram that was opened, or as the version that was put on screen, is kept in their words.
- **Out of git:** the app puts a `.gitignore` with `*` into the folder before anything else, which covers itself, too. So the versions get into no commit, and `git worktree remove` does not refuse because of them. One that is there already stays as it is, whatever it says.
- **Back on screen:** a dialog lists the versions with their time and whose they are. The one that the user chooses comes on screen as one step of the history, like a reload, and the file stays as it is until the next save. The button for it appears with the first version. Whose version it is, only the browser storage of the app knows. The file itself is a plain diagram. If the file given at the start is broken or gone, a version of it opens in its place, unsaved. The history begins with it, so the window does not promise a way back there, and asks first if the diagram on screen has unsaved edits.
- **When nothing can be kept** (no right to write, a full disk, something else in the place of the folder), nothing is replaced without a word. A bar asks before a load, and a dialog before a save.
- **A file that is gone gets a new folder only after half a minute**, or when the window goes on to another diagram. It may be going away together with all around it, when a git worktree is removed, and a new folder would stay behind there. Where the folder is there already, the last content goes into it after a few seconds, as for a file that cannot be read.

## Protections

A diagram can come from somebody else, together with its folder. So `versions.rs`

- follows no link: neither a link or junction in the place of the folder nor links in it are read, written or removed, and new files are created only where nothing is,
- removes only plain files whose name is exactly that of a version of this diagram,
- puts the versions of a version that was opened itself next to it, so that the folders do not nest,
- keeps what a diagram behind a link holds next to that file, so that nothing private gets into the folder with the link. Once that file is gone, it keeps nothing.

The temporary file of a save follows the same rule (`write_new` in `disk.rs`): its name cannot be guessed, and it is created only where nothing is. Before, a link that was waiting there led the save to any other file.

A diagram can also try to keep the window from noticing. Where a part of it cannot be compared (nested too deep, say), it is like no other diagram, not even like itself. Then nothing is taken for known, and more is kept rather than less. The ends that stand for the id of an edge are a list, which no id in a file can be.

The names that the bar shows come out of the file. They are shown as text, on one line and cut.

## Alternatives Considered

- **Comparing with the diagram at the last message only:** misses "send, edit, send" (see above).
- **Merging both sides:** the window knows which edits came undone and could put them back into the change. But a node can have lost its group, or an edge its end, and a wrong merge is worse than a question. The versions make it possible to look at both.
- **Versions with the data of the app:** would stay behind when a worktree is removed, and an agent could not read them.
- **Every save as a version:** ten places would last for a few minutes. Git does this better.
- **A note in the file about whose version it is:** would make it something else than the diagram that was kept.

## Known Limits

- What an agent takes back after the window was closed is not noticed, and not kept.
- What the user drew before the window was opened does not count as an edit: nobody has told the window whose it is. A change that takes it back is loaded without a question, and the diagram as it was opened is in the earlier versions.
- Every time that a diagram is opened counts: the first change after that takes one of the ten places. Whoever opens a file again after each change of an agent has the last ten states of it, and no older ones.
- An item that the user has deleted and that comes back under another id and in another place is loaded without a question. The diagram without it is in the earlier versions.
- If the window is closed within half a minute after the file has gone, and there is no folder for its versions yet, what the file held last is lost.
- Unsaved edits are kept when the user answers a question. If the window is closed before that, they are lost, as always.
- If the folder came with the diagram, its own `.gitignore` decides whether git sees the versions. If versions were committed there, git tracks these files, and a checkout or merge can replace versions of the same name.
- Another program can still write between the look at the file and its replacement (see the known limits of the reload).
- A question also comes when the agent takes an edit back because the user asked for it.
- After Save As over another file, the window does not know what that one held. If an agent writes its old text there again, it is loaded without a question, and the user's diagram is in the earlier versions.
- A longer text, such as a description, is one value. If the user adds a paragraph and the agent adds a line to the old text, the result is another new value. It is loaded without a question, and the user's text is in the earlier versions.
- Unsaved edits that the user replaces with an earlier version come back with `Ctrl+Z` only.

## Tests

- `versions.rs`, `disk.rs`: numbers and limits, names that look alike, other files in the folder, links and junctions, errors, and git with a real worktree.
- `go tool test`: `desktopUndone`, `desktopUndone2` and `desktopUndone3` (what is a reason to ask, and what is not; the third one is about refused changes and other ids), `desktopVersions` and `desktopVersions2` (what is kept and when, the list, failures, and things that happen meanwhile), `desktopLastSave` and `desktopLastSave2` (what the user saved last, while something else is on screen, nobody answers or the file is gone), `desktopOpened` (the diagram as it was opened), `desktopLeaves` (the window goes on to another diagram, or a dialog is open), `desktopSteps` (an agent that breaks the file again and again), `desktopGone`, `desktopGone2` and `desktopGone3` (a file that goes away), `desktopWaitsVersion`, `desktopWaitsMend` and `desktopWaitsKeep` (a broken file at the start), and `desktopForms`, `desktopParts` and `desktopExamples` (the comparison: many ways to write a diagram, every part of one, and all examples).
- `webview_tests.rs`: the four steps above with the real page and a real file, and the way back.
