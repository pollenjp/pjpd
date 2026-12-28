// What the content script and the settings page share: which files are diagrams, how their content reaches pJPD, the
// settings and the texts. Both load this file first, as a classic script in the same scope.
'use strict';

// A .json file is looked into only up to MAX_CHECK_BYTES, a diagram is shown up to MAX_DIAGRAM_BYTES. Chrome takes
// addresses of 2 MB, and the diagram travels in one (payloadOf).
const MAX_CHECK_BYTES = 1024 * 1024;
const MAX_DIAGRAM_BYTES = 5 * 1024 * 1024;
const MAX_PAYLOAD_CHARS = 2000000;

const isObject = v => !!v && typeof v === 'object' && !Array.isArray(v);

// ---- Files ----
// The path of a file page of GitHub: the repository, then <ref>/<path>. A ref can have slashes, so where it ends is not known.
const FILE_PAGE = /^(\/[^/]+\/[^/]+)\/blob\/([^/]+\/.+)$/;

// The file whose page has this path, or null when it is no file page or when the name rules a diagram out.
// kind: 'diagram' when the name says so, 'json' when only the content can tell (judge).
function fileOf(pathname) {
  const m = FILE_PAGE.exec(pathname);
  if (!m) return null;
  let name;
  try { name = decodeURIComponent(m[2].slice(m[2].lastIndexOf('/') + 1)); } catch { return null; }
  const kind = /\.pjpd\.?json$/i.test(name) ? 'diagram' : /\.json$/i.test(name) ? 'json' : null;
  return kind && { repo: m[1].slice(1), name, kind, rawPath: `${m[1]}/raw/${m[2]}` };
}

// The path of the raw file at the very commit that the page shows, or null when the page does not tell it.
// The raw file of a branch can be the one of five minutes ago: raw.githubusercontent.com keeps it that long, whatever the
// request says. GitHub's page carries its commit, but not as a documented interface, so everything about it is checked,
// and the branch is there to fall back on.
function rawPathOfCommit(doc, pathname) {
  try {
    const [, repo, file] = FILE_PAGE.exec(pathname);
    const { payload } = JSON.parse(doc.querySelector('script[data-target="react-app.embeddedData"]').textContent);
    const { path, refInfo } = [payload, ...Object.values(payload)].find(part => isObject(part) && part.refInfo && part.path);
    if (decodeURIComponent(file) !== `${refInfo.name}/${path}` || !/^[0-9a-f]{40,64}$/.test(refInfo.currentOid)) return null;
    return `${repo}/raw/${refInfo.currentOid}/${file.split('/').slice(-path.split('/').length).join('/')}`;
  } catch { return null; }
}

// What the content of a .json file says: 'diagram' when it names pJPD as its editor, the way pjpd-core::classify tells it for
// the desktop app; 'maybe' when it reads as a diagram but does not say so, since other tools for graphs write the same shape;
// or null.
function judge(text) {
  const json = text.replace(/^\uFEFF/, '');
  let d;
  try { d = JSON.parse(json); } catch {
    // Broken further on. pJPD writes its editor first, so this is still told, and pJPD then says what is wrong with the file.
    return /^\s*\{\s*"editor"\s*:\s*\{\s*"name"\s*:\s*"pJPD"/.test(json) ? 'diagram' : null;
  }
  if (!isObject(d)) return null;
  if (isObject(d.editor) && d.editor.name === 'pJPD') return 'diagram';
  return hasShapeOfDiagram(d) ? 'maybe' : null;
}

// Nodes with ids, and edges ([from, to, …] or {from, to}) that all join two of them.
function hasShapeOfDiagram({ nodes, edges }) {
  if (!Array.isArray(nodes) || !Array.isArray(edges) || !edges.length) return false;
  const isId = v => (typeof v === 'string' && v !== '') || typeof v === 'number';
  if (!nodes.every(n => isObject(n) && isId(n.id))) return false;
  const ids = new Set(nodes.map(n => String(n.id)));
  return edges.every(e => {
    const [from, to] = Array.isArray(e) ? e : isObject(e) ? [e.from, e.to] : [];
    return [from, to].every(v => isId(v) && ids.has(String(v)));
  });
}

// The bytes of a file as pJPD takes them in its address (#load=): gzip, then base64url.
async function payloadOf(bytes) {
  const zipped = await new Response(new Blob([bytes]).stream().pipeThrough(new CompressionStream('gzip'))).arrayBuffer();
  const u = new Uint8Array(zipped), chunk = 0x8000;
  let binary = '';
  for (let i = 0; i < u.length; i += chunk) binary += String.fromCharCode(...u.subarray(i, i + chunk));
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

// ---- Settings (chrome.storage.sync, under one key) ----
const DEFAULTS = Object.freeze({ show: 'window', corner: 'top-right', width: 480, height: 320, lang: 'auto', theme: 'github' });
const CHOICES = {
  show: ['window', 'button', 'nothing'],
  corner: ['top-left', 'top-right', 'bottom-left', 'bottom-right'],
  lang: ['auto', 'en', 'ja'],
  theme: ['github', 'system', 'light', 'dark'],
};
const SIZES = { width: [240, 1200], height: [160, 900] }; // least and most, in px

// The settings in stored, with the default for everything that is missing or cannot be.
function cleanSettings(stored) {
  const from = isObject(stored) ? stored : {}, out = {};
  for (const key of Object.keys(DEFAULTS)) {
    const v = from[key];
    if (CHOICES[key]) out[key] = CHOICES[key].includes(v) ? v : DEFAULTS[key];
    else out[key] = Number.isFinite(v) ? Math.min(SIZES[key][1], Math.max(SIZES[key][0], Math.round(v))) : DEFAULTS[key];
  }
  return out;
}
const readSettings = async () => cleanSettings((await chrome.storage.sync.get('settings')).settings);
const writeSettings = settings => chrome.storage.sync.set({ settings });

const langOf = settings => (settings.lang !== 'auto' ? settings.lang : /^ja\b/i.test(navigator.language) ? 'ja' : 'en');
// GitHub says on <html> which theme it shows: light, dark, or auto for the system's.
function themeOf(settings, doc) {
  if (settings.theme !== 'github') return settings.theme;
  const mode = doc.documentElement.dataset.colorMode;
  return mode === 'light' || mode === 'dark' ? mode : 'system';
}

// ---- Texts ----
const TEXTS = {
  en: {
    open: 'Open in pJPD',
    expand: 'Expand over the whole window',
    back: 'Close',
    backTip: 'Back to the page (Esc)',
    close: 'Close the preview',
    loading: 'Loading the diagram…',
    edited: 'Edited here, not saved',
    notSaved: 'Edits here are not saved, neither in this browser nor on GitHub. To keep them, use Export JSON.',
    label: name => `${name} in pJPD`,
    tooLarge: 'This diagram is too large for the preview.',
    refused: status => `GitHub did not hand out this file (HTTP ${status}).`,
    unreachable: 'The file could not be read from GitHub. Check the connection and reload the page.',
    reloaded: 'The extension was updated. Reload the page to use it again.',
  },
  ja: {
    open: 'pJPD で開く',
    expand: '画面いっぱいに広げる',
    back: '閉じる',
    backTip: 'ページに戻る (Esc)',
    close: 'プレビューを閉じる',
    loading: '図を読み込み中…',
    edited: 'ここで編集 (保存されません)',
    notSaved: 'ここでの編集は、このブラウザにも GitHub にも保存されません。残すには「JSON を出す」を使ってください。',
    label: name => `${name} (pJPD)`,
    tooLarge: 'この図は大きすぎて、プレビューでは表示できません。',
    refused: status => `GitHub からファイルを受け取れませんでした (HTTP ${status})。`,
    unreachable: 'GitHub からファイルを読めませんでした。接続を確かめて、ページを読み直してください。',
    reloaded: '拡張機能が更新されました。使うにはページを読み直してください。',
  },
};
function textOf(lang, key, ...args) {
  const v = TEXTS[lang][key];
  return typeof v === 'function' ? v(...args) : v;
}
