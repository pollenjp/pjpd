// The settings page of the extension, which is also the popup of its toolbar button. A change is stored at once, and the
// pages of GitHub that are open take it from there (content.js).
'use strict';

const PAGE_TEXTS = {
  en: {
    'show': 'When you open a diagram on GitHub',
    'show-window': 'Show it in a small window',
    'show-button': 'Show only a button',
    'show-button-hint': 'The diagram is read when you press it',
    'show-nothing': 'Show nothing',
    'place': 'Place and size of the window',
    'top-left': 'Top left', 'top-right': 'Top right', 'bottom-left': 'Bottom left', 'bottom-right': 'Bottom right',
    'width': 'Width', 'height': 'Height',
    'lang': 'Language', 'lang-auto': "The browser's",
    'theme': 'Theme of the diagram', 'theme-github': 'The same as GitHub', 'theme-system': 'The same as the system', 'theme-light': 'Light', 'theme-dark': 'Dark',
    'saved': 'Saved', 'failed': 'Could not be saved. Try again.',
    'note': 'The extension reads the file whose page is open, with the login that this browser has on GitHub. The diagram stays in this browser.',
  },
  ja: {
    'show': 'GitHub で図を開いたとき',
    'show-window': '小窓に図を出す',
    'show-button': 'ボタンだけを出す',
    'show-button-hint': '図は、押したときに読みます',
    'show-nothing': '何も出さない',
    'place': '小窓の場所と大きさ',
    'top-left': '左上', 'top-right': '右上', 'bottom-left': '左下', 'bottom-right': '右下',
    'width': '幅', 'height': '高さ',
    'lang': '言語', 'lang-auto': 'ブラウザと同じ',
    'theme': '図の配色', 'theme-github': 'GitHub と同じ', 'theme-system': 'システムと同じ', 'theme-light': 'ライト', 'theme-dark': 'ダーク',
    'saved': '保存しました', 'failed': '保存できませんでした。もう一度試してください。',
    'note': '拡張機能は、開いているページのファイルを、このブラウザの GitHub のログインで読みます。図はこのブラウザの外へ出ません。',
  },
};

const form = document.forms[0], status = document.getElementById('status');
let settings;

(async () => {
  settings = await readSettings();
  render();
})();

form.addEventListener('submit', ev => ev.preventDefault());
form.addEventListener('change', async () => {
  const chosen = Object.fromEntries(new FormData(form));
  settings = cleanSettings({ ...chosen, width: parseFloat(chosen.width), height: parseFloat(chosen.height) });
  render();
  try {
    await writeSettings(settings);
    status.textContent = PAGE_TEXTS[langOf(settings)].saved;
  } catch {
    status.textContent = PAGE_TEXTS[langOf(settings)].failed;
  }
});

function render() {
  const lang = langOf(settings);
  document.documentElement.lang = lang;
  for (const e of document.querySelectorAll('[data-text]')) e.textContent = PAGE_TEXTS[lang][e.dataset.text];
  status.textContent = '';
  for (const [name, value] of Object.entries(settings)) form.elements[name].value = value;
  for (const [name, [min, max]] of Object.entries(SIZES)) {
    Object.assign(form.elements[name], { min, max });
    form.style.setProperty('--' + name, settings[name]);
  }
}
