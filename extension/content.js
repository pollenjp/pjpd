// Shows the pJPD diagram of the file page that is open on GitHub: in a small window, or behind a button, and from there in a
// view that covers the whole browser window. lib.js runs before this file and tells which files are diagrams.
//
// The diagram may come from anyone who can write to a repository, so it is only ever opened in a frame with pjpd.html
// (index.html of this repository). The manifest makes that a sandboxed page: an origin of its own that is nobody's, no
// extension API, no storage, and a CSP that lets it load only from raw.githubusercontent.com. Opened with ?embed=, it runs no
// scripts of descriptions either. What this script adds to GitHub's page itself is built from elements and text, never from
// HTML in a string.
'use strict';

let settings;
let preview = null; // what the extension shows on the page that is open, or null
let at = null; // the path of the page that was looked at last
let asLoaded = true; // whether that page is the one that the browser loaded, and not one that GitHub moved on to
let visit = new AbortController(); // stops what was started for the page once it is left

(async () => {
  settings = await readSettings();
  chrome.storage.sync.onChanged.addListener(async () => {
    const before = settings;
    settings = await readSettings();
    const onlyMoved = ['show', 'lang', 'theme'].every(key => settings[key] === before[key]);
    // What is being read or was edited stays as it is until the next page.
    if (preview && (onlyMoved || preview.state === 'full' || preview.edited)) preview.place();
    else look();
  });
  addEventListener('message', ev => {
    if (preview?.frame && ev.source === preview.frame.contentWindow) preview.hear(ev.data);
  });
  // In the full view keys are for pJPD and for the bar above it, not for the shortcuts of GitHub's page behind them.
  for (const type of ['keydown', 'keypress', 'keyup']) {
    addEventListener(type, ev => { if (preview?.state === 'full') ev.stopPropagation(); }, true);
  }
  // GitHub goes from page to page without loading them. The Navigation API tells of each step, after the address has changed.
  navigation.addEventListener('currententrychange', follow);
  follow();
})();

function follow() {
  // The extension was updated or removed: this script belongs to the old one and can do nothing any more.
  if (!chrome.runtime?.id) {
    navigation.removeEventListener('currententrychange', follow);
    leave();
    return;
  }
  // GitHub also replaces the entry of a page with the same address, several times over.
  if (location.pathname === at) return;
  asLoaded = at === null;
  at = location.pathname;
  look();
}

function leave() {
  visit.abort();
  preview?.remove();
  preview = null;
}

// Looks at the page that is open and shows what its file asks for.
async function look() {
  leave();
  const { signal } = visit = new AbortController(), file = fileOf(at);
  if (!file || settings.show === 'nothing') return;
  if (file.kind === 'diagram' && settings.show === 'button') {
    preview = new Preview(file, 'button', signal); // reads the file only when it is pressed
    return;
  }
  const got = await readFile(file, file.kind === 'diagram' ? MAX_DIAGRAM_BYTES : MAX_CHECK_BYTES, signal);
  if (signal.aborted) return;
  let home = settings.show;
  if (file.kind === 'json') {
    const says = got.bytes && judge(new TextDecoder().decode(got.bytes));
    if (!says) return;
    if (says === 'maybe') home = 'button';
  }
  if (got.status === 404) return; // the page itself says that there is no such file
  preview = new Preview(file, home, signal, got);
}

// Reads a file through the address behind GitHub's own Raw button, with the session that the browser has there: that is all
// it takes for a private repository. Returns {bytes}, or {problem (a key of TEXTS), status}.
async function readFile(file, limit, signal) {
  const exact = asLoaded && rawPathOfCommit(document, location.pathname);
  try {
    const res = await fetch(exact || file.rawPath, { credentials: 'same-origin', cache: exact ? 'default' : 'no-cache', signal });
    // GitHub can answer with a page in place of the file, to sign in for example.
    if (!res.ok || /^text\/html\b/i.test(res.headers.get('Content-Type'))) return { problem: 'refused', status: res.status };
    const bytes = await readUpTo(res.body, limit);
    return bytes ? { bytes } : { problem: 'tooLarge' };
  } catch { return { problem: 'unreachable' }; }
}

// The bytes of a stream, or null as soon as there are more than limit. The rest is then not fetched.
async function readUpTo(stream, limit) {
  const reader = stream.getReader(), parts = [];
  for (let size = 0; ;) {
    const { done, value } = await reader.read();
    if (done) return new Uint8Array(await new Blob(parts).arrayBuffer());
    size += value.length;
    if (size > limit) { reader.cancel(); return null; }
    parts.push(value);
  }
}

class Preview {
  // home: what it is while it does not cover the window, 'window' or 'button'. got: what readFile returned, if it was asked.
  constructor(file, home, signal, got = {}) {
    Object.assign(this, { file, home, signal, bytes: got.bytes, lang: langOf(settings), state: null, frame: null, loading: false, ready: false, edited: false, waits: 12 });
    this.build();
    this.place();
    document.documentElement.append(this.host); // not in <body>, which GitHub puts a new one in place of
    this.show(home);
    if (got.problem) this.say(got.problem, got.status);
    else if (home === 'window') this.load();
  }

  text(key, ...args) { return textOf(this.lang, key, ...args); }

  part(name) { return this.root.querySelector('.' + name); }

  build() {
    this.host = document.createElement('div');
    this.root = this.host.attachShadow({ mode: 'closed' });
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(STYLE);
    this.root.adoptedStyleSheets = [sheet];
    const button = (name, press, tip, ...content) => {
      const b = element('button', { type: 'button', className: name, title: tip, onclick: press }, ...content);
      if (!b.textContent) b.setAttribute('aria-label', tip);
      return b;
    };
    this.dialog = element('dialog', { lang: this.lang, ariaLabel: this.text('label', this.file.name) },
      element('div', { className: 'bar' },
        drawing(MARK),
        button('open', () => this.open(), '', this.text('open')),
        element('span', { className: 'repo', title: this.file.repo }, this.file.repo),
        element('span', { className: 'name', title: this.file.name }, this.file.name),
        element('span', { className: 'edited', title: this.text('edited') }, this.text('edited')),
        element('span', { className: 'saving', title: this.text('notSaved') }, this.text('notSaved')),
        button('expand', () => this.open(), this.text('expand'), drawing(EXPAND)),
        button('close', () => leave(), this.text('close'), drawing(CROSS)),
        button('back', () => this.back(), this.text('backTip'), this.text('back'), element('kbd', {}, 'Esc'))),
      element('div', { className: 'body' },
        element('p', { className: 'message', role: 'status' }),
        // Over the small diagram: a click spreads it, and the wheel goes on scrolling GitHub's page.
        element('button', { type: 'button', className: 'cover', tabIndex: -1, ariaHidden: 'true', title: this.text('expand'), onclick: () => this.open() })));
    this.root.append(this.dialog);
    // A press on the bar beside its buttons would take the keyboard from pJPD and give it to nobody.
    this.part('bar').addEventListener('mousedown', ev => { if (!ev.target.closest('button')) ev.preventDefault(); });
    // Esc while the keyboard is on the bar. (From the frame it comes as a message.) Chrome lets a page hold the dialog open
    // only so often, and then closes it by itself.
    this.dialog.addEventListener('cancel', ev => { ev.preventDefault(); this.back(); });
    this.dialog.addEventListener('close', () => { if (this.state === 'full' && !this.dialog.open) this.back(); });
  }

  // Puts the window into its corner. In a top corner it starts below GitHub's buttons for the file, so as not to cover them.
  place() {
    const { style, dataset } = this.dialog, raw = document.querySelector('[data-testid="raw-button"]')?.getBoundingClientRect();
    dataset.corner = settings.corner;
    style.setProperty('--width', `${settings.width}px`);
    style.setProperty('--height', `${settings.height}px`);
    const below = !!raw && raw.bottom > 0 && raw.bottom < innerHeight / 2;
    style.setProperty('--top', `${below ? Math.round(raw.bottom) + 12 : 96}px`);
    // Where they are not in sight, GitHub may still be drawing the page that it has moved to.
    if (!below && this.waits-- > 0) setTimeout(() => { if (!this.signal.aborted) this.place(); }, 250);
  }

  // state: 'window', 'button' or 'full'. It is one dialog and one frame in all of them, so that pJPD is loaded once and keeps
  // what was edited.
  show(state) {
    const full = state === 'full', wasFull = this.state === 'full';
    this.state = this.dialog.dataset.state = state;
    if (full && !wasFull) {
      this.dialog.removeAttribute('open');
      this.dialog.showModal();
      this.scrolling = document.documentElement.style.overflow;
      document.documentElement.style.overflow = 'hidden'; // or GitHub's page scrolls behind it
    } else if (!full) {
      if (wasFull) {
        this.dialog.close();
        document.documentElement.style.overflow = this.scrolling;
      }
      this.dialog.setAttribute('open', ''); // show() would take the keyboard from GitHub's page
    }
    this.reach();
  }

  // Tells pJPD which view to show, and gives it the keyboard in the full one. Before it is ready it could take neither.
  reach() {
    if (!this.ready) return;
    const full = this.state === 'full';
    if (full) this.frame.focus();
    this.frame.contentWindow.postMessage({ pjpd: 'view', view: full ? 'editor' : 'diagram' }, '*');
  }

  back() {
    this.show(this.home);
    this.part(this.home === 'window' ? 'expand' : 'open').focus({ preventScroll: true });
  }

  open() {
    this.show('full');
    this.load();
  }

  // Reads the file, if that is still to be done, and hands it to pJPD in the frame.
  async load() {
    if (this.frame || this.loading) return;
    if (!chrome.runtime?.id) { this.say('reloaded'); return; }
    this.loading = true;
    this.say('loading');
    const got = this.bytes ? { bytes: this.bytes } : await readFile(this.file, MAX_DIAGRAM_BYTES, this.signal);
    const payload = got.bytes ? await payloadOf(got.bytes) : '';
    this.loading = false;
    if (this.signal.aborted) return;
    if (got.problem || payload.length > MAX_PAYLOAD_CHARS) { this.say(got.problem || 'tooLarge', got.status); return; }
    const query = new URLSearchParams({ embed: this.state === 'full' ? 'editor' : 'diagram', lang: this.lang, theme: themeOf(settings, document) });
    this.frame = element('iframe', {
      title: this.text('label', this.file.name),
      allow: 'clipboard-write *', // for Copy in Export JSON and Export Diff. "*": the sandbox has no origin to name
      referrerPolicy: 'no-referrer',
      src: `${chrome.runtime.getURL('pjpd.html')}?${query}#load=${payload}`,
    });
    this.part('body').prepend(this.frame);
  }

  // What pJPD tells from the frame (see "Embedded in another page" in index.html).
  hear(message) {
    if (!isObject(message)) return;
    if (message.pjpd === 'ready') { this.ready = true; this.say(null); this.mark(false); this.reach(); }
    if (message.pjpd === 'edited') this.mark(message.edited === true);
    if (message.pjpd === 'escape' && this.state === 'full') this.back();
  }

  mark(edited) {
    this.edited = edited;
    this.dialog.classList.toggle('was-edited', edited);
  }

  // A text in place of the diagram, or none (null).
  say(key, ...args) { this.part('message').textContent = key ? this.text(key, ...args) : ''; }

  remove() {
    if (this.state === 'full') document.documentElement.style.overflow = this.scrolling;
    this.host.remove();
  }
}

function element(tag, props, ...content) {
  const e = Object.assign(document.createElement(tag), props);
  e.append(...content);
  return e;
}

// A small drawing: shapes are [tag, attributes] on a 16 x 16 grid.
function drawing(shapes) {
  const NS = 'http://www.w3.org/2000/svg', svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', '0 0 16 16');
  svg.setAttribute('aria-hidden', 'true');
  for (const [tag, attributes] of shapes) {
    const shape = document.createElementNS(NS, tag);
    for (const [name, value] of Object.entries(attributes)) shape.setAttribute(name, value);
    svg.append(shape);
  }
  return svg;
}
const line = d => ['path', { d, fill: 'none', stroke: 'currentColor', 'stroke-width': 1.5, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' }];
const box = (x, y, stroke, fill) => ['rect', { x, y, width: 5.5, height: 4.5, rx: 1.2, stroke, fill, 'stroke-width': 1.3 }];
const EXPAND = [line('M9.5 2.5h4v4M13.5 2.5 9 7M6.5 13.5h-4v-4M2.5 13.5 7 9')];
const CROSS = [line('M4 4l8 8M12 4l-8 8')];
const MARK = [line('M6.5 4h3M3.75 6.5v5.8h1.5M12.25 6.5v5.8h-1.5'), // pJPD's icon: three boxes and their lines
  box(1, 1.75, '#3b82f6', '#dbeafe'), box(9.5, 1.75, '#10b981', '#d1fae5'), box(5.25, 10, '#f59e0b', '#fef3c7')];

// The colors are GitHub's own (its variables reach into a shadow root), so that the window follows the theme of the page.
const STYLE = `
:host { all: initial; }
dialog {
  --h: min(var(--height), calc(100vh - 32px));
  position: fixed; inset: auto; z-index: 90; box-sizing: border-box; flex-direction: column; margin: 0; padding: 0; overflow: hidden;
  max-width: none; max-height: none; border: 1px solid var(--borderColor-default, #d1d9e0); border-radius: 8px;
  background: var(--bgColor-default, #fff); color: var(--fgColor-default, #1f2328);
  box-shadow: var(--shadow-floating-large, 0 8px 24px rgba(31, 35, 40, .2));
  font: 13px/1.5 var(--fontStack-system, system-ui, sans-serif);
}
dialog[open] { display: flex; }
dialog[data-state="window"] { width: min(var(--width), calc(100vw - 32px)); height: var(--h); }
dialog[data-state="button"] { --h: 36px; }
dialog[data-corner^="top"] { top: max(16px, min(var(--top), calc(100vh - 16px - var(--h)))); }
dialog[data-corner^="bottom"] { bottom: 16px; }
dialog[data-corner$="left"] { left: 16px; }
dialog[data-corner$="right"] { right: 16px; }
dialog[data-state="full"] { inset: 0; width: auto; height: auto; border: 0; border-radius: 0; }

.bar { display: flex; flex: none; align-items: center; gap: 8px; height: 34px; padding: 0 4px 0 10px;
  background: var(--bgColor-muted, #f6f8fa); border-bottom: 1px solid var(--borderColor-default, #d1d9e0); }
dialog[data-state="button"] .bar { border-bottom: 0; }
.bar span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.name { font-weight: 600; }
.edited { color: var(--fgColor-attention, #9a6700); }
.repo, .saving { color: var(--fgColor-muted, #59636e); }
/* Whose file this is and that nothing is saved can be read however long the name is: that one its author has chosen. */
.repo { flex: none; max-width: 30%; }
.saving { flex: 1 0 min(260px, 30%); }

button { display: inline-flex; flex: none; align-items: center; justify-content: center; gap: 6px; box-sizing: border-box; margin: 0; padding: 0 8px; height: 26px;
  border: 0; border-radius: 6px; background: transparent; color: inherit; font: inherit; cursor: pointer; }
button:hover { background: var(--control-transparent-bgColor-hover, rgba(129, 139, 152, .15)); }
button:focus-visible { outline: 2px solid var(--focus-outlineColor, #0969da); outline-offset: -2px; }
svg { flex: none; width: 16px; height: 16px; }
:is(.expand, .close) { width: 26px; padding: 0; color: var(--fgColor-muted, #59636e); }
.expand { margin-left: auto; }
.open { font-weight: 600; }
.back { margin-left: auto; border: 1px solid var(--borderColor-default, #d1d9e0); background: var(--bgColor-default, #fff); }
kbd { font: 11px/1 var(--fontStack-monospace, ui-monospace, monospace); color: var(--fgColor-muted, #59636e); }

.body { position: relative; flex: 1; min-height: 0; }
iframe { display: block; width: 100%; height: 100%; border: 0; }
.message { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; margin: 0; padding: 16px;
  text-align: center; color: var(--fgColor-muted, #59636e); background: var(--bgColor-default, #fff); }
.message:empty { display: none; }
.cover { position: absolute; inset: 0; width: 100%; height: 100%; border-radius: 0; cursor: zoom-in; }
.cover:hover { background: transparent; box-shadow: inset 0 0 0 2px var(--focus-outlineColor, #0969da); }

/* What each state shows */
dialog:not(.was-edited) .edited,
dialog:not([data-state="button"]) .open,
dialog[data-state="button"] :is(.name, .body),
dialog[data-state="full"] :is(.edited, .expand, .close),
dialog:not([data-state="window"]) :is(.expand, .cover),
dialog:not([data-state="full"]) :is(.repo, .saving, .back) { display: none; }
`;
