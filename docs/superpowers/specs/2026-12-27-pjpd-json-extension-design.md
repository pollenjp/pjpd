# pJPD File Names: `.pjpd.json` for the Examples and Downloads

## Goal

- The file name alone shows that a file is a pJPD diagram, while GitHub and text editors still treat it as JSON.
- Every way to open a diagram offers all three extensions: `.json`, `.pjpd.json` and `.pjpdjson`.

## Names After the Change

| Where | Name |
| --- | --- |
| `examples/` in the repository | `<id>.pjpd.json` and `<id>.ja.pjpd.json` (were `<id>.json` and `<id>.ja.json`) |
| **Download** in **Export JSON** | `<name>.pjpd.json` (was `<name>.json`) |
| Output of `go tool build` and `go tool export` | `<name>.html`, `<name>.svg` and `<name>.png`, whichever of the three extensions the input has |
| Samples that the desktop app, the ZIP and the MSI ship | `<id>.pjpdjson` and `<id>.ja.pjpdjson`, as before |
| **Save As** in the desktop app | `<name>.pjpdjson`, as before |
| Sample IDs | `<id>` and `<id>.ja`, as before |

The shipped samples keep `.pjpdjson` because Windows looks only at what follows the last dot, so `.pjpdjson` is the one it can associate directly with the app.

## Design

- **Examples**: the 24 files are renamed, and their content does not change.
- **Readers of `examples/`**: they read `*.pjpd.json` and drop that whole extension.
  - Dropping only `.json` would turn the ID into `webapp.pjpd` and the shipped name into `webapp.pjpd.pjpdjson`.
  - They are `sampleUrl()` in `index.html`, `collectSamples()` in `scripts/internal/build`, `build.rs` of `pjpd-app`, the two Windows packaging scripts and the GitHub Pages workflow.
  - `pjpd-core::examples` prefers `.pjpdjson` (an installed app), then `.pjpd.json` (the repository, for development runs), then plain `.json` (as before).
- **Output names of the CLI**: `build.TrimDiagramExt()` drops `.pjpd.json`, `.pjpdjson` or `.json` in any case, and both tools use it.
- **Two inputs, one output**: `x.json` and `x.pjpd.json` in the same folder now both export to `x.svg`, so `go tool export` stops instead of overwriting the first image.
- **File pickers**: `accept` of both diagram inputs becomes `.json,.pjpd.json,.pjpdjson,application/json`, and the labels next to them name the new extension.
- **Already open to all three, so unchanged**: dropping a file on the page or on the desktop app, the desktop app's Open dialog (its `json` filter also matches `*.pjpd.json`) and the `.json` dispatcher.

## Alternatives Considered

- **`.pjpdjson` for the examples too**: one extension everywhere, but GitHub and text editors no longer recognize the files as JSON without extra configuration.
- **Copies under the old names**: old URLs would keep working, but every sample would exist twice and the two could drift apart.
- **Reading both `*.json` and `*.pjpd.json` from `examples/`**: two files could then claim the same ID, and the page can only ask GitHub for one name.

## What Breaks

- A copy of `index.html` taken from the repository before this change and opened as a file reads the samples from `main`, so every sample but the default one answers 404.
- Links to `examples/<id>[.ja].json` on `main`, in `#gh=` links too, and to `https://pollenjp.github.io/pjpd/examples/<id>[.ja].json` stop working.
- The deployed page and copies saved from it, built HTML files, installed desktop apps, and links that name a tag or a commit from before keep working.

## Tests

- **Names in `examples/`**: `scripts/repo_test.go` compares the whole folder with the IDs in `SAMPLES`, and checks that the Pages workflow copies the renamed files.
- **CLI**: unit tests cover the output name for each extension and the collision, and the end-to-end suite exports inputs with all three.
- **Editor**: the end-to-end suite covers the sample URLs, the name of the download, `accept`, and opening each extension through both inputs and a drop.
- **Shipped names**: `pjpd-core` lists the repository's own examples by ID, `pjpd-app` compares the files that `build.rs` staged with `examples/`, and both packaging scripts reject any name other than `<id>[.ja].pjpdjson`.
