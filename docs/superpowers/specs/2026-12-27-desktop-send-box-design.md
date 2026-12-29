# pJPD Desktop App: Write to the Coding Agent

## Goal

The user looks at a diagram that a coding agent wrote and wants to say "change this" or ask "what is this?" about what they see, again and again, without describing in the terminal which box they mean. Together with the reload of the open file (`2026-12-27-desktop-file-reload-design.md`), this closes the loop:

```text
agent ── writes the diagram file ──▶ file ── the app notices and reloads ──▶ window
window ── Send: saves unsaved edits, hands a message to the send command ──▶ agent
```

## Who Knows Whom

Each direction has its own address. Both are fixed when the app starts, and neither is in the diagram JSON.

| Direction | Address | |
| --- | --- | --- |
| agent → window | the path of the diagram file | The agent only writes the file. |
| window → agent | the send command, given as arguments of the app | The app starts it with the message. What it does, and which agent it reaches, is up to whoever starts the app. The app knows no terminal and no agent. |

The two are tied together by the program that starts the app, because only that one knows both the file and the agent. The app keeps the pair in memory and writes it nowhere. Two agents with two diagrams are two windows, and the label in the box tells them apart.

## Design

- **Arguments:** `pjpd-app [<file>] [--send-label <label>] [--send-command <program> [<argument>…]]` (`launch.rs`). `--send-command` takes everything after it, so that a launcher passes a plain list of arguments and never has to nest quotes.
- **Starting the command** (`send.rs`): without a shell and without a console window. Every `{text}` in the arguments becomes the message. Without one, the message goes to standard input. The program itself is never a place for `{text}`. An exit code other than 0 is a failure, and so is a run of more than 90 seconds, which ends with the command and the programs it started being stopped (they share a job object on Windows, and a process group elsewhere): a `.cmd` file is run by `cmd.exe`, and the tool behind it would otherwise go on and deliver the message after all. The limit is long because a command that types into a terminal may wait for the user to stop typing there.
- **Before sending, the file has to be what the user sees.** The page compares the content of the file, takes in or asks about outside changes, and saves unsaved edits. If that loads a change, the message waits for another press, because the user has not seen what it would be about. If another diagram is opened meanwhile, nothing goes out either. A diagram without a file of its own gets one through Save As. A file that cannot be read as a diagram stays as it is and the message says so, because a broken file is a good reason to write.
- **The message** says in its first line where it comes from and what in it is the user's: the kind in the second line, and the words below a marker line, which it names. The diagram, the file, the layers and step on screen and the selected items follow in separate lines. Then come the marker and the user's words.
- **Placement and minimize:** The box floats in the top-left corner of the canvas at the end of `#topBars` (independent of the right side panel, so folding the edit panel leaves it usable, and file-status bars above it push it down instead of covering it). A minimize button shrinks it into a compact chip in the top-left corner (remembered per mode in `localStorage`, with a small dot when an unsent draft or error is waiting inside).
- **Without a send command** (a double-click in File Explorer), the button copies the same message, and the box starts minimized as the compact chip.

## Security

The app gains a way to run a program, so these rules hold:

- The command comes only from the arguments of the process. A diagram, a URL, `localStorage` or a file next to the diagram may come from somebody else and is never read for it.
- It runs only when the user presses **Send**.
- **Names in the diagram are somebody else's words.** The agent takes the message for the user's, so:
  - The first two lines hold nothing from the diagram. The first one says that the kind in the second is the user's choice, and that otherwise only what stands below the marker, a line like `--- 7f3a9c21d04be586 ---`, is the user's. An agent that takes no orders from data must not take the kind for data.
  - A diagram cannot imitate the marker. It is made of 64 random bits (`crypto.getRandomValues`) for each message, when the message is put together. Until then it is not on screen, in the file, in the URL or in `localStorage`. If the rest of the message happens to hold the same characters, others are made. So the user's words would begin in the right place even if a name got a line break through one day. Only the copy of a message that failed keeps its marker, because it is the same message.
  - A name cannot start a line of its own, close its quotes or run on for ever. Neither can the reason why a file cannot be read, which names ids out of the file.
  - Nothing from the diagram goes out that the window has not shown. The box shows the lines about the selection as they are sent, with the ids of the items, and the bar over the diagram shows the reason why a file cannot be read. An item's id goes along only if it looks like one. The id of the diagram stays out: nothing shows it, and the path says which diagram it is. Invisible characters are dropped.
  - All this shows the agent whose words are whose. It cannot keep the agent from following an instruction that is written in a name.
- **Control characters** other than line breaks and tabs are dropped from the whole message. It may end up typed into a terminal, where an escape sequence could press keys.
- **A shell must not read the message**, or a name in a diagram could run a command without any agent. The app uses none, but two kinds of send commands bring one in. In a script such as `sh -c "my-agent-cli '{text}'"`, the message becomes code, so `{text}` is refused in an argument that holds more than the name of an option besides it. That needs no list of programs. Other programs hand their arguments on to a shell: `cmd /c`, `powershell -Command`, `ssh`, `wsl.exe` without `-e`, and the `bash.exe` that comes with Windows, even with a script file. The app knows the usual ones, looks behind `wsl.exe -e` as well, and points to standard input. It also refuses a script that uses its argument without quotes, as in `sh -c 'my-agent-cli $1' sh '{text}'`: the shell would split the message, and a name could add options to the agent's command. (Windows PowerShell 5.1 drops the inner quotes of `'my-agent-cli "$1"'`, so a careful user can end up there.) It cannot know all of them, so the README explains the rule.
- **Scripts in descriptions must not reach the commands of the app.** On Windows this rests on less than it seems. WebView2 runs initialization scripts in every frame, whatever Tauri asks for, so the description frame gets Tauri's API *and* the key that calls need. What stops its scripts is:
  1. the content security policy of the frame, which blocks the requests that calls use,
  2. its opaque origin (`sandbox` without `allow-same-origin`), which Tauri refuses calls from, and which keeps the frame out of the page,
  3. WebView2, which delivers the messages that Tauri falls back to only from the top page.

  A frame without 1 and 2 does reach the commands. `webview_tests.rs` checks both: that the description frame cannot, by any of these ways and with the key, and that a plain frame can, so that the test would notice.

## Alternatives Considered

- **The command in a configuration file or in the diagram:** opening a diagram could then decide what runs.
- **Knowing terminals or agents by name:** every tool would need its own code here, and the address of an agent (a pane, a session) is only known to whoever starts the app.
- **An empty line above the user's words:** it is in the right place only as long as every single text from the diagram is put on one line. Users write empty lines, too, and an agent can overlook one.
- **A local server or a socket for the agent:** needs a protocol on both sides. A file and a command are things every agent can already use.
- **Comments stored in the diagram JSON, answers shown in the app, a send box in the browser:** left out for now.

## Tests

- `launch.rs`, `send.rs`: which arguments belong to whom, both ways of passing the text, commands with which a shell would read it, failures, the time limit, and commands that do not read, say a lot or leave a program running. The command is a stand-in: the test binary itself.
- `go tool test`: `desktopSend` (the message and its marker, the order of saving and sending, failures, names), `desktopCopy` (no send command, with a diagram and a browser profile that try to bring one) and `desktopFrame` (scripts of a description).
- `webview_tests.rs`: a message from the real page to a real program, and the frame of a description against the real commands.
