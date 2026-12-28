# Privacy Policy of pJPD for GitHub

日本語: [PRIVACY.ja.md](PRIVACY.ja.md)

Last changed: December 28, 2026

This is the privacy policy of **pJPD for GitHub**, the browser extension by pollenJP that shows diagrams in pJPD's JSON format on their file pages on GitHub. Its source code is in [`extension/`](https://github.com/pollenjp/pjpd/tree/main/extension).

**In short:** the extension reads the `.json` or `.pjpdjson` file whose page you have open on GitHub and, if it is a diagram, draws it on that page. It keeps only your settings. The developer receives nothing. There is no server behind the extension, no analytics and no advertising.

## What it reads

| What | When | What for |
| --- | --- | --- |
| The address of the page | On every page of `https://github.com/` | To see whether it is the page of a file that can be a diagram |
| The content of the file | On the page of a file whose name ends in `.json` or `.pjpdjson` | To see whether it is a diagram, and to draw it |
| Three things on the page around the file: the commit that it shows, its color theme, and the place of the **Raw** button | On the page of such a file | To ask for the same version of the file, to match the theme, and to place the window |
| The language of the browser | When it shows something | To choose between English and Japanese |

- With the setting **Show only a button**, `.pjpd.json` and `.pjpdjson` files are read when you press the button. Other `.json` files are still read at once, to see whether they are diagrams. With **Show nothing**, no file is read.
- It takes nothing else from GitHub's pages. It takes no password, cookie or access token from them or from the browser, and never asks for one.

## Where it goes

- **The request for the file goes to GitHub.** The extension asks `github.com` for the file the way GitHub's own **Raw** button does, and GitHub hands it out from `raw.githubusercontent.com`. Your browser adds your GitHub login to the request to `github.com`, as it does whenever you open a page there. That is why the extension also works for files in private repositories that you can open yourself.
- **In the full view you can open other files.** For **Open from GitHub** and for pJPD's samples, the extension asks `raw.githubusercontent.com` for the file that you choose, without your login. While a sample is open, it does so again when you switch the language. A file that you open from your own computer is read in the tab and sent nowhere.
- **Both hosts belong to GitHub.** From a request they learn what every web server does, such as your IP address and which file is asked for. The [GitHub Privacy Statement](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement) says what GitHub does with that. All requests use HTTPS.
- **The diagram and your changes to it go nowhere else.** They stay in the tab, in a closed-off frame that can load nothing from any other host. They are not shared with anybody, and nothing is sold.
- **Links**, in a diagram or in the editor, open their site only when you click them.

## What it keeps

- **Your settings**, once you have changed one: what opens by itself, the corner and the size of the window, the language and the diagram theme. The browser stores them (`chrome.storage.sync`). If you are signed in to the browser and it syncs your extensions, it also carries them to your other computers through your account. In Chrome that is your Google Account, and the [Google Privacy Policy](https://policies.google.com/privacy) applies.
- **Nothing else**: no diagrams, no changes to them and no addresses of pages. Your changes are gone when you close the small window or leave the page, unless you export them yourself.
- **The browser itself** may keep copies on your computer for a while: the file in its cache, as for every page that you open, and the diagram in the data from which it restores closed tabs.
- When you remove the extension from a browser, that browser deletes the settings. What Chrome has saved in your Google Account can be [deleted there](https://support.google.com/chrome/answer/185277).

## What it is used for

Only to show you the diagram and to remember your settings. The developer never gets to see any of it, and it is not used for advertising, for credit decisions or for anything else.

The use of information received from Google APIs will adhere to the [Chrome Web Store User Data Policy](https://developer.chrome.com/docs/webstore/program-policies/user-data-faq), including the [Limited Use](https://developer.chrome.com/docs/webstore/program-policies/limited-use) requirements.

The Chrome Web Store gives the developer totals, such as how many people install and use the extension, and shows the reviews that they write. That comes from the store, not from the extension.

## Changes to this policy

When the extension starts to handle data in another way, it tells you so, and this page changes with it. The [history of this page](https://github.com/pollenjp/pjpd/commits/main/extension/PRIVACY.md) shows what changed and when.

## Questions

Ask in the [issues of the repository](https://github.com/pollenjp/pjpd/issues). Everybody can read them, so please leave out private diagrams.
