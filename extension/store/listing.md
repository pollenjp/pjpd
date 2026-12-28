# Chrome Web Store: What Goes Where

What to enter in the [Developer Dashboard](https://chrome.google.com/webstore/devconsole) for **pJPD for GitHub**, tab by tab in the order of its menu. The texts in the boxes are ready to paste.

- The publisher name of the account is **pollenJP**.
- The rules were read on December 28, 2026. Where the dashboard words a field differently, go by what it asks for.
- The store takes [inaccurate answers](https://developer.chrome.com/docs/webstore/program-policies/listing-requirements) as a violation. When the extension reads, sends or keeps something new, change its code, [`PRIVACY.md`](../PRIVACY.md), [`PRIVACY.ja.md`](../PRIVACY.ja.md), the README and this page together, and then the dashboard. The extension itself then has to [tell its users](https://developer.chrome.com/docs/webstore/program-policies/disclosure-requirements), too.

## Package

Build the package from the tag of a release after `v0.2.2`, the last one without `_locales`:

```sh
go tool build-extension --zip   # writes extension/pjpd-for-github-<version>.zip
```

Upload it with [**Add new item**](https://developer.chrome.com/docs/webstore/publish#upload-your-item) the first time, and from then on with [**Upload New Package**](https://developer.chrome.com/docs/webstore/update#uploading-an-updated-zip-file) in this tab.

The store takes an update only with a [larger version](https://developer.chrome.com/docs/webstore/update#uploading-an-updated-zip-file) than the one before. The version is that of pJPD, so an update of the extension comes with a release of pJPD. This goes for a draft that has never been published, too: the store's guide asks for a larger version [with every upload](https://developer.chrome.com/docs/webstore/prepare#manifest) and names no exception.

## Store listing

The page in the store comes in the languages that the package has in [`_locales`](../_locales): English, the default, and Japanese. Visitors who use the store in another language get the English page. (The store does not document this, but the pages of other extensions show it.) Some fields are filled in once for each language, all the others once.

### Once for each language

Choose the language at the top of the tab, under [**Current editing language**](https://developer.chrome.com/docs/webstore/cws-dashboard-listing#localize_your_listing). Fill in its fields and press **Save draft**. Then do the same for the other language.

| Field | English – en (default) | Japanese – ja |
| --- | --- | --- |
| Title, Summary | Nothing. They come from the package. | Nothing. They come from the package. |
| Description | [The English text](#description-in-english-up-to-16000-characters) | [The Japanese text](#description-in-japanese-up-to-16000-characters) |
| Localized screenshots | The five files in [`en`](en), in the order below | The five files in [`ja`](ja), in the order below |
| Localized promo video | Nothing. It is [optional](https://developer.chrome.com/docs/webstore/cws-dashboard-listing#graphic-assets). | Nothing |

The screenshots show the same in both languages:

| | English | Japanese | What it shows |
| --- | --- | --- | --- |
| 1 | [`screenshot-1-window.png`](en/screenshot-1-window.png) | [`screenshot-1-window.png`](ja/screenshot-1-window.png) | The small window on the page of a file |
| 2 | [`screenshot-2-editor.png`](en/screenshot-2-editor.png) | [`screenshot-2-editor.png`](ja/screenshot-2-editor.png) | The full view, with the description of a node |
| 3 | [`screenshot-3-dark.png`](en/screenshot-3-dark.png) | [`screenshot-3-dark.png`](ja/screenshot-3-dark.png) | A larger window in the dark theme |
| 4 | [`screenshot-4-steps.png`](en/screenshot-4-steps.png) | [`screenshot-4-steps.png`](ja/screenshot-4-steps.png) | A walk through a diagram, step by step |
| 5 | [`screenshot-5-settings.png`](en/screenshot-5-settings.png) | [`screenshot-5-settings.png`](ja/screenshot-5-settings.png) | The settings |

`go tool make-store-images` takes all the pictures again. It needs the network: it opens the examples of this repository on GitHub, without signing in. Do this when the look of the extension changes, since screenshots have to show the [latest version](https://developer.chrome.com/docs/webstore/best-listing).

### Once for all languages

| Field | What to enter |
| --- | --- |
| Category | **Developer Tools**. It is for people who keep diagrams next to their code. ([Categories](https://developer.chrome.com/docs/webstore/best-practices#choose-category-well)) |
| Language | **English**, if the tab still asks for one |
| Store icon | [`icon-128.png`](icon-128.png) |
| Global screenshots, global promo video | Nothing. The store shows them [after those of the language](https://developer.chrome.com/docs/webstore/cws-dashboard-listing#order_of_graphic_assets), so English ones would end up on the Japanese page. |
| Small promo tile | [`promo-small.png`](promo-small.png). It [cannot be localized](https://developer.chrome.com/docs/webstore/cws-dashboard-listing#localize_your_listing) and has no words on it. |
| Marquee promo tile | Nothing. It is optional. |
| Official URL | None. It needs a site that is verified in Google Search Console. |
| Homepage URL | `https://github.com/pollenjp/pjpd#browser-extension-for-github-chrome--edge` |
| Support URL | `https://github.com/pollenjp/pjpd/issues` |
| Mature content | Off |

Press **Save draft** again. The tabs after this one are the same for all languages, too: they are filled in once, in English.

### The two descriptions

- **Both have to say the same.** The dashboard [compares the languages](https://developer.chrome.com/docs/webstore/cws-dashboard-listing#ensure_consistency_between_localizations) and warns of a longer review where they differ. The warning does not stop you: look at both again, and submit them if they agree.
- **The part on what the extension reads, sends and keeps has to stay in both.** It is the [prominent disclosure](https://developer.chrome.com/docs/webstore/program-policies/disclosure-requirements) that the store asks for. The store's [troubleshooting page](https://developer.chrome.com/docs/webstore/troubleshooting) accepts it here, while its [FAQ](https://developer.chrome.com/docs/webstore/program-policies/user-data-faq) wants it in the extension's own interface. There, the note on the settings page says it in short.

### Description in English (up to 16,000 characters)

```text
See diagram files on GitHub as diagrams, right on their pages.

pJPD is a free, open-source editor for architecture diagrams that keeps each diagram in one JSON file. When you open such a file in a repository, you see lines of JSON. With this extension, the page shows the diagram too. It reads the file that you have open, draws it in your browser, and sends it nowhere.

WHAT YOU GET
- A small window in a corner of the file page shows the diagram.
- One click spreads it over the whole browser window, in the full pJPD editor: zoom in, look at one layer at a time, go through the steps, read the descriptions. Esc takes you back to the page.
- You can try out changes there. They are not saved anywhere. To keep them, copy or download them with Export JSON.
- In the settings you choose what opens by itself (the window, only a button, or nothing), the corner and the size of the window, English or Japanese, and a light or dark theme.

WHICH FILES IT SHOWS
- Files whose names end in .pjpd.json or .pjpdjson, up to 5 MiB (less with many pictures in them).
- Other .json files up to 1 MiB that hold a pJPD diagram. A file that only has the shape of a diagram gets a button instead of the window.

WHAT IT READS, SENDS AND KEEPS
- It looks at the address of each page that you open on github.com. If it is the page of a .json or .pjpdjson file, it reads that file, to see whether it is a diagram. From the page it takes only the commit that is shown, the color theme and the place of the Raw button.
- It asks for the file the way the Raw button does, with the login that your browser has on GitHub. So it works in private repositories too, for files that you can open yourself. It never asks for a password or an access token.
- In the editor you can also open a file from your computer, another file from a public repository, or pJPD's samples. The first stays on your computer, the others come from raw.githubusercontent.com.
- Nothing is sent to the developer. There is no tracking and no advertising.
- It keeps only your settings. If you use sync in Chrome, they follow you to your other computers.
- Privacy policy: https://github.com/pollenjp/pjpd/blob/main/extension/PRIVACY.md

LIMITS
- It works on the file pages of github.com, not on pull requests and not on GitHub Enterprise Server.
- Scripts in the descriptions of a diagram never run.

Source code (MIT license), help and bug reports: https://github.com/pollenjp/pjpd

pJPD for GitHub is an independent project. It is not made, endorsed or sponsored by GitHub, Inc. GitHub is a trademark of GitHub, Inc.
```

### Description in Japanese (up to 16,000 characters)

```text
GitHub にある図のファイルを、そのページで図として見られます。

pJPD は、構成図 1 つを 1 つの JSON ファイルに保存する、無料・オープンソースのエディタです。リポジトリでそのファイルを開くと、ふつうは JSON の文字だけが並びます。この拡張機能を入れると、同じページに図も出ます。開いているファイルを読んでブラウザの中で描くだけで、図はどこにも送りません。

できること
- ファイルのページの隅に、小窓で図を出します。
- 図をクリックすると、ブラウザの画面いっぱいに広がり、pJPD のエディタ全体が使えます。拡大したり、レイヤーを 1 つずつ見たり、手順をたどったり、説明を読んだりできます。Esc でページに戻ります。
- 広げた画面では、編集も試せます。編集はどこにも保存されません。残すときは「JSON を出す」でコピーかダウンロードをします。
- 設定で、自動で出すもの (小窓・ボタンだけ・何も出さない)、小窓の場所と大きさ、言語 (英語・日本語)、配色 (ライト・ダーク) を選べます。

図が出るファイル
- 名前が .pjpd.json か .pjpdjson で終わるファイル (5 MiB まで。画像を多く含むファイルでは、上限がもっと小さくなります)
- ほかの .json で、中身が pJPD の図のもの (1 MiB まで)。形だけが図と同じファイルには、小窓の代わりにボタンを出します。

読むもの・送るもの・保存するもの
- github.com で開いた各ページのアドレスを見ます。.json か .pjpdjson のファイルのページなら、図かどうかを見るためにそのファイルを読みます。ページから取り出すのは、表示中のコミット・配色・Raw ボタンの位置だけです。
- Raw ボタンと同じやり方で、ブラウザの GitHub のログインを使って読みます。そのため、非公開のリポジトリでも、自分で開けるファイルなら使えます。パスワードやアクセストークンを尋ねることはありません。
- エディタでは、自分の PC のファイル、公開リポジトリのほかのファイル、pJPD の見本も開けます。PC のファイルはどこにも送りません。ほかの 2 つは raw.githubusercontent.com から読みます。
- 開発者には何も送りません。追跡も広告もありません。
- 保存するのは設定だけです。Chrome の同期を使っていると、ほかの PC にも引き継がれます。
- プライバシーポリシー: https://github.com/pollenjp/pjpd/blob/main/extension/PRIVACY.ja.md

できないこと
- 使えるのは github.com のファイルのページだけです。プルリクエストの画面と GitHub Enterprise Server では動きません。
- 図の説明の中のスクリプトは動きません。

ソースコード (MIT ライセンス)・質問・不具合の報告: https://github.com/pollenjp/pjpd

pJPD for GitHub は独立したプロジェクトです。GitHub, Inc. が作ったもの・推奨するもの・支援するものではありません。GitHub は GitHub, Inc. の商標です。
```

## Privacy

### Single purpose description (up to 1,000 characters)

```text
Show diagram files as diagrams on their file pages on GitHub. When the user opens the page of a .json or .pjpdjson file, the extension reads that file. If it holds a diagram in the format of pJPD, an open-source diagram editor, the extension draws the diagram on the page: in a small window, or behind a button if the user prefers that. The user can spread it over the whole browser window, in pJPD's editor, to read it closely and to try out changes, which are not saved. On all other pages the extension shows nothing. It never changes anything on GitHub.
```

### Permission justification for `storage` (up to 1,000 characters)

```text
Keeps the user's settings for showing diagrams: what opens by itself, the corner and the size of the window, the language and the color theme. chrome.storage.sync is used so that the settings are the same on the user's other computers. Nothing else is stored: no diagrams, no addresses of pages and no other data of the user.
```

### Host permission justification for `https://github.com/*` (up to 1,000 characters)

The [narrowest permission](https://developer.chrome.com/docs/webstore/program-policies/permissions) that does the job is asked for, and this is why it cannot be narrower.

```text
The extension works only on GitHub. https://github.com/* is the only match pattern of its content script, and there is no other host permission.

A narrower pattern such as https://github.com/*/*/blob/* would not work: GitHub moves from page to page without loading a new document, and Chrome adds a content script only when a document loads. The extension would be missing on every file page that the user reaches by clicking.

On each page the script looks at the address. Only on the page of a file whose name ends in .json or .pjpdjson does it do more: it reads that file with a GET request to GitHub's address for raw files, if possible at the commit that the page shows. If it is a diagram, the script draws it, by default below the Raw button and in the page's color theme. The request comes from the page, so that it also works for private files that the signed-in user can open. The script takes no cookies, passwords or tokens and never writes to GitHub.
```

### Remote code

Answer: **No, I am not using remote code.**

All code is in the package. What the extension reads from the network is JSON, and [data is not remote code](https://developer.chrome.com/docs/extensions/develop/migrate/remote-hosted-code). The rules also [exempt what runs in sandboxed pages](https://developer.chrome.com/docs/webstore/program-policies/mv3-requirements), such as the one that draws the diagram. In case the form or a reviewer asks for more (up to 1,000 characters):

```text
All code is in the package. From the network the extension reads only JSON files, from github.com and raw.githubusercontent.com. It parses them with JSON.parse and never runs anything in them.

pjpd.html, the page that draws the diagram, is a sandboxed page without extension APIs. Its content security policy allows no script from elsewhere and no connection except to raw.githubusercontent.com.

The descriptions in a diagram can hold HTML. pjpd.html shows it in an iframe whose sandbox does not allow scripts. The same editor can allow them on its own website, after a click. The extension always opens pjpd.html with ?embed=, which switches this off and hides the button (EMBED in the code).
```

### Data usage

Tick what this table says. What an extension handles has to be disclosed [even if it stays on the user's device](https://developer.chrome.com/docs/webstore/program-policies/user-data-faq). What the boxes mean is written in the [form itself](https://developer.chrome.com/docs/webstore/cws-dashboard-privacy) and in the [FAQ on user data](https://developer.chrome.com/docs/webstore/program-policies/user-data-faq).

| Box | Tick | Why |
| --- | --- | --- |
| Personally identifiable information | no | The extension looks for no names, addresses or numbers. What a diagram says is website content. |
| Health information | no | Not handled |
| Financial and payment information | no | Not handled |
| Authentication information | no | The browser adds its GitHub login to the request for the file by itself. The extension does not get to see it, and takes no cookies, passwords or tokens. |
| Personal communications | no | Not handled |
| Location | no | Not handled |
| **Web history** | **yes** | The extension looks at the address of every page that is opened on github.com. It makes no list of them and forgets each with the next, so the words of the form ("the list of web pages a user has visited") would allow a "no". But the FAQ, to which the store [points for the meaning of the boxes](https://developer.chrome.com/docs/webstore/troubleshooting), counts every address. The feature that needs them, showing the diagram on its page, then has to be [described prominently](https://developer.chrome.com/docs/webstore/program-policies/limited-use) in the store and in the extension. The description above and the note on the settings page do that. This was the closest call. |
| User activity | no | Clicks and keys only work the extension's own window. In the full view it also keeps keys from GitHub's shortcuts. None are recorded. |
| **Website content** | **yes** | The extension reads the file whose page is open. |

The dashboard gets [new boxes in January 2027](https://developer.chrome.com/blog/cws-updates-dec-2026). Once they are there:

| Box | Tick | Why |
| --- | --- | --- |
| **Other user data** | **yes** | It is for data that leaves the device and fits no other box. The settings do that when the user syncs extensions in Chrome. |
| I do not collect any user data | no | It contradicts the boxes above. |

The explanation for **Other user data** (up to 1,000 characters):

```text
The settings of the extension: what opens by itself, the corner and the size of the window, the language and the color theme. They are saved with chrome.storage.sync, so that Chrome can carry them to the user's other computers if the user syncs extensions. They are used for nothing else, and the developer does not receive them.
```

Then certify all three statements. All are [required](https://developer.chrome.com/docs/webstore/cws-dashboard-privacy), and all are true:

- **I do not sell or transfer user data to third parties, outside of the approved use cases.** The only transfers are the requests to GitHub, for the file and for what the user opens in the editor, and Chrome's own sync of the settings. The extension needs them for what it does.
- **I do not use or transfer user data for purposes that are unrelated to my item's single purpose.**
- **I do not use or transfer user data to determine creditworthiness or for lending purposes.**

### Privacy policy URL

```text
https://github.com/pollenjp/pjpd/blob/main/extension/PRIVACY.md
```

It opens without signing in, and its history shows every change. The store knows this address, so the file must stay where it is.

## Distribution

| Field | What to enter |
| --- | --- |
| Payments | **Free of charge**. Nothing can be bought in it. |
| Visibility | **Public**. The other settings go through the [same review](https://developer.chrome.com/docs/webstore/cws-dashboard-distribution). |
| Distribution | **All regions** |

## Test instructions

The user name and the password stay empty: everything can be tried [without an account](https://developer.chrome.com/docs/webstore/cws-dashboard-test-instructions).

### Additional instructions (up to 500 characters)

```text
No account is needed.
1. Open https://github.com/pollenjp/pjpd/blob/main/examples/webapp.pjpd.json
2. A window with the diagram appears at the top right of the code.
3. Click the diagram: it fills the browser window, in the editor. Esc goes back.
4. Click the extension's toolbar button and choose another corner: the window moves at once.
5. Open the README of the repository: nothing is shown.
More diagrams: https://github.com/pollenjp/pjpd/tree/main/examples
```
