# pJPD Browser Extension: Diagrams on GitHub File Pages

## Goal

- Whoever keeps diagrams in a GitHub repository, a private one too, sees the diagram on the file's own page instead of its JSON.
- A small window in the top-right corner shows the diagram. A button spreads it over the whole browser window, with the full pJPD editor, and `Esc` or **Close** goes back.
- What it shows is the version on GitHub, never an edit left over in the browser.

## Not in Scope

- The Chrome Web Store and the release assets.
- GitHub Enterprise Server.
- Before/after comparison on the pages of pull requests.
- Saving, committing or anything else that writes to GitHub.

## What Appears Where

The extension acts on file pages, `https://github.com/<owner>/<repo>/blob/<ref>/<path>`, and nowhere else.

| File | How it is recognized | What appears by default |
| --- | --- | --- |
| `*.pjpd.json`, `*.pjpdjson` (any case, also a file named just `.pjpd.json`) | by its name | the small window |
| another `*.json` up to 1 MiB with `editor.name` `"pJPD"` at the top level | by its content, as `pjpd-core::classify` does; also when the JSON is broken further on, if `editor` comes first, as pJPD writes it | the small window |
| another `*.json` up to 1 MiB without pJPD's `editor`, with `nodes` that have ids and `edges` that all join two of them | by its content | only a button **Open in pJPD**, because other graph tools write the same shape |
| any other `*.json`, one over 1 MiB, any other file | | nothing |

A setting decides how a diagram's page starts: the small window (default), only the button, or nothing.

- **Only the button**: pJPD is loaded when the button is pressed, and the diagram opens over the whole window. A file recognized by its name is not even downloaded before that. The others have to be, to be recognized.
- **Nothing**: the extension reads no file at all.

## Parts

```text
github.com page
├─ content script: lib.js + content.js (reads the address and the file, draws the window)
└─ closed shadow root on <html>
   └─ <dialog>: title bar, buttons
      └─ <iframe> chrome-extension://<id>/pjpd.html?embed=…&lang=…&theme=…#load=…
         └─ index.html as it is, in the extension's sandbox (opaque origin, its own CSP)
```

- **`extension/`** holds the sources: `manifest.json`, `lib.js` (pure functions, settings, texts), `content.js`, `options.html`, `options.css` and `options.js`. It does not hold a copy of `index.html`. The oldest Chrome that it takes is 105, for the newest feature in use (`:has()` in the settings page).
- **`go tool build-extension [<folder>]`** (pure Go) puts together a folder that **Load unpacked** takes, `extension/dist` by default: the sources, `index.html` byte for byte as `pjpd.html`, the desktop app's icons, `LICENSE`, and the version of `app/Cargo.toml` in the manifest.
  - The version in the source manifest is a placeholder that Chrome refuses, so that loading `extension/` itself by mistake fails at once instead of half working.
  - The tool only overwrites its own files. It stops at a folder that holds anything else and never deletes anything.

## Reading the File

- **Request**: the content script fetches `/<owner>/<repo>/raw/<ref>/<path>` of the same origin with `credentials: 'same-origin'`. This is the request behind GitHub's own **Raw** button, so a private repository answers to the session the viewer already has. GitHub redirects to `raw.githubusercontent.com`, which gets no cookies. The extension never sees or asks for a token.
- **Freshness**: `raw.githubusercontent.com` keeps the answer for a branch for up to five minutes, whatever the query or the headers say. A preview of the old version next to the new code would be wrong.
  - A page that was loaded as a whole carries the commit it shows (`refInfo.currentOid` in `react-app.embeddedData`). When that data names the same file as the address, the commit takes the place of the ref, and the answer is exact.
  - That data is not a documented interface, so the ref stays the fallback, also after a navigation inside the page.
- **Size**: reading stops at 1 MiB for a file that is only being checked and at 5 MiB for a diagram. Chrome takes addresses up to 2 MB, so a diagram whose compressed form does not fit says so in the window.
- **Failures**: a 404 shows nothing, since the page itself is GitHub's 404. (Only a button that has read nothing yet shows on such a page, and says so when it is pressed.) Any other failure shows a short message in the window. A file that is not a valid diagram shows pJPD's own list of errors.

## Following GitHub's Navigation

- GitHub changes pages without loading them, so the content script runs on all of `https://github.com/*` and looks only at the address until a file page comes up.
- It listens to `currententrychange` of the Navigation API, which reaches a content script for every push, replace and traversal. GitHub replaces the entry several times with the same address, so only a changed path counts.
- A new path removes the window at once, aborts the request, and starts over. An answer that arrives late belongs to a window that is gone and is dropped.
- The host element hangs on `<html>`, not on `<body>`, which GitHub's Turbo replaces.

## The Window

- **One frame**: the small window and the full view are the same `<dialog>` and the same frame, shown with `show`-like and `showModal()`. Expanding is instant, and edits, the step and the place that the full view was zoomed to survive `Esc`.
- **Small**: title bar with the file name, **Expand** and **Close**. The frame lies under a transparent button, so that the wheel scrolls GitHub's page and a click anywhere expands.
- **Full**: a bar with the repository, the file name, the sentence that edits are not saved, and **Close**. A long file name, which its author has chosen, takes no room from the others. The frame has the focus, a press on the bar leaves it there, and GitHub's shortcuts behind the view get no keys.
- **`Esc`** first closes what pJPD has open (a menu, a dialog, a description, selected nodes, the cursor in a text field) and then the full view. While the cursor is inside an HTML description it does nothing, there as in pJPD itself, because that frame runs no script that could pass it on.
- **Edited**: once the diagram differs from the one on GitHub, the title bar of the small window says that it was edited here and not saved.
- **Place**: in a top corner the window starts right below GitHub's row of file buttons (found by the **Raw** link, else 96 px from the top), so that it does not cover **Raw**, **Copy** and **Edit**. After a navigation it moves there as soon as GitHub has drawn them.
- Colors come from GitHub's own CSS variables, so the frame around the diagram follows GitHub's theme.

## Settings

The options page, also shown by the extension's toolbar button, writes to `chrome.storage.sync`. Open GitHub pages take a change at once, except a window that is spread out or was edited.

| Setting | Values | Default |
| --- | --- | --- |
| On a diagram's page | small window, only a button, nothing | small window |
| Corner | top right, bottom right, top left, bottom left | top right |
| Size | 240–1200 × 160–900 px | 480 × 320 px |
| Language | the browser's, English, Japanese | the browser's |
| Theme of the diagram | GitHub's, the system's, light, dark | GitHub's |

## Changes to `index.html`

Everything below depends on `?embed=diagram` or `?embed=editor`. Without it, the page looks and behaves as before.

- **`?embed=diagram`** shows only the canvas: no header, bars, panels, grips, hint or legend box. Dragging pans and the wheel zooms; nothing can be edited, by pointer or by key.
- **`?embed=editor`** shows the whole editor.
- **Nothing of a diagram is saved in either**: edits, views and permissions for scripts are neither read nor written, so that the diagram in the address always wins. The 🔒 LOCAL ONLY tooltip and the guide say so instead of naming `localStorage`.
- **Nothing shows before the diagram does**: the page stays hidden until the diagram in the fragment is open, so that the default sample does not flash. The fragment stays in the address, so that loading only the frame again shows the same diagram. A diagram that cannot be opened leaves the list of errors on the page, in place of a dialog that could be closed, and no sample.
- **Fitting**: the diagram is fitted again when the frame changes size, unless the viewer has moved or zoomed it. The diagram alone always starts fitted, and the editor comes back where it was moved or zoomed to.
- **Messages** (`postMessage`), none of which carries anything of the diagram:

| From | Message | When |
| --- | --- | --- |
| the frame | `{pjpd: 'ready'}` | the diagram of the fragment is open, or has failed |
| the frame | `{pjpd: 'edited', edited: true}` (or `false`) | it starts or stops to differ from the diagram of the fragment (a sample or another file opened in its place differs too) |
| the frame | `{pjpd: 'escape'}` | `Esc` had nothing left to close |
| the embedding page | `{pjpd: 'view', view: 'diagram'}` (or `'editor'`) | switches the view |

The frame listens only to its parent window, and the content script only to its own frame.

## Security

- **Permissions**: `storage` and the content script on `https://github.com/*`. No host permissions, no background script, no `tabs`, `cookies` or `webNavigation`.
- **Reach of the page**: `web_accessible_resources` lists only `pjpd.html`, only for `https://github.com/*`.
- **Isolation of the diagram**: `pjpd.html` is a sandboxed page. It has an opaque origin, no `chrome.*`, no storage, no cookies, and runs in another process than GitHub's page. A diagram comes from whoever wrote the file, and the page opens it without being asked, so this matters.
- **CSP of the sandbox**: `default-src 'none'`, inline scripts and styles, images and fonts from `data:` only, and `connect-src https://raw.githubusercontent.com` for **Open from GitHub** and the samples. It keeps a diagram from loading anything from any other host, which backs up what `AGENTS.md` asks of `index.html`.
- **Scripts of descriptions never run** with `?embed=`, and there is no button to allow them. A CSP does not keep a running script from looking up names, opening connections (`preconnect`, `prerender`, WebRTC), taking the keyboard or replacing the clipboard. On its own page pJPD leaves that choice to the viewer, but here somebody else's file opens by itself on a page where the viewer is logged in.
- **Sandbox flags**: scripts, popups (links open as normal tabs, as on the public page), modals (**Reset** asks), downloads (**Download**, **Export Image**). Never `allow-same-origin`, top navigation or forms.
- **No HTML from strings**: the content script builds its elements with DOM calls and `textContent`. File names and texts of a diagram never become markup of GitHub's page.
- **Network**: the only requests of the extension go to `github.com` and `raw.githubusercontent.com`: for the file through GitHub's redirect, and for **Open from GitHub** and the samples directly. `AGENTS.md`, the README and the privacy section state this apart from the rule for `index.html`.

## Tests

- **Go unit tests**: the built folder (the files the manifest names exist, `pjpd.html` equals `index.html`, the version), the exact permissions, matches, sandbox flags and CSP, and the refusal of a foreign folder.
- **`go tool test`, editor suites**: `?embed=diagram` and `?embed=editor` as described above, and that a page without `?embed=` still stores edits and does not refit.
- **`go tool test-extension`**, also run by `go tool test`: loads the built extension into headless Chromium or Chrome over the DevTools pipe (`Extensions.loadUnpacked`, which branded Chrome accepts too). A local TLS server plays `github.com` and `raw.githubusercontent.com`, with GitHub's CSP header, navigation without loading and a session cookie. Nothing reaches the real GitHub.
  - It covers the recognition of files and addresses, the window, the full view, `Esc`, edits, navigation with a late answer, the settings page, and that no other host is ever contacted, also with a hostile diagram.
- The DevTools client of `detail-clicks` moves to a package that both use. As there, Windows skips this part because Go cannot hand over the pipe.

## Alternatives Considered

- **A normal extension page in the frame**: MV3 forbids its inline scripts, and its `localStorage` would bring back old edits in place of the version on GitHub.
- **An iframe of the public pJPD page**: GitHub's `frame-src` blocks it, and private diagrams would pass through a page on the network.
- **Sending the diagram by `postMessage`**: has no size limit, but needs a target origin of `*`, because the sandbox has none, and a second way in next to `#load=`.
- **`chrome.webNavigation`** to follow GitHub: one more permission for what the Navigation API already tells.
- **Reading the file's text from GitHub's page**: not a documented interface, cut off for large files and gone after a navigation inside the page.
- **A second frame for the full view**: loads pJPD twice and drops the edits on `Esc`.

## Calls Made Here

These were left open and are settled as follows.

- **A `.json` with another tool's `editor`** is judged by its shape, like one without `editor`: files from before pJPD had its name carry the old one.
- **The button** opens the full view directly, and `Esc` goes back to the button: whoever chose it does not want a window over the code.
- **Closing the small window** lasts until the page is loaded again, another file is opened or a setting is changed. It drops edits without asking, like leaving the page.
- **The samples** stay reachable in the full view and come from GitHub, from the `main` branch, as in any unchanged copy of `index.html`.
- **Edits are not guarded** against leaving the page. The bar says that they are not saved, and **Export JSON** takes them along.
- **The plain text of the options page and the window** is English or Japanese like the editor. The manifest is English only.

## Known Limits

- After a navigation inside GitHub, a branch that was pushed to in the last five minutes may show the version before. Reloading the page shows the new one.
- An icon pack is kept in the browser's storage, which the sandbox does not have. Icons that a diagram takes from a pack (`iconKey`) show their built-in icon, and a pack loaded in the full view lasts until the page is left.
- Files in Git LFS have not been tried.
