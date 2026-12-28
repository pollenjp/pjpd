//! What the app was started with:
//!
//! ```text
//! pjpd-app [<diagram file>] [--send-label <label>] [--send-command <program> [<argument>…]]
//! ```
//!
//! The arguments are the only source of the send command. A diagram, a URL, the page's storage and files next to the
//! diagram may come from somebody else, so nothing ever reads a command from them.

use std::ffi::{OsStr, OsString};
use std::path::{Path, PathBuf};

use serde::Serialize;

/// Stands for the message in the arguments of the send command.
const TEXT: &str = "{text}";

#[derive(Debug, Default, PartialEq, Eq)]
pub struct Launch {
    pub file: Option<PathBuf>,
    pub send: Option<SendTarget>,
}

/// Where the send box of the page sends its messages: a program that is started once for each of them.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SendTarget {
    pub label: String,
    pub program: OsString,
    pub args: Vec<OsString>,
}

/// A [`SendTarget`] for display: the short label, and the whole command behind it.
#[derive(Debug, Serialize)]
pub struct SendTargetInfo {
    label: String,
    command: Vec<String>,
}

impl Launch {
    /// Reads the arguments after the program's own name.
    pub fn from_args(args: impl IntoIterator<Item = OsString>) -> Self {
        let mut args = args.into_iter();
        let mut launch = Self::default();
        let mut label = None;
        while let Some(arg) = args.next() {
            match arg.to_str() {
                // Everything from here on belongs to the command, whatever it looks like.
                Some("--send-command") => {
                    launch.send = args.next().map(|program| SendTarget {
                        label: label.take().unwrap_or_else(|| program_name(&program)),
                        program,
                        args: args.by_ref().collect(),
                    });
                }
                Some("--send-label") => {
                    label = args
                        .next()
                        .map(|label| label.to_string_lossy().trim().to_string())
                        .filter(|label| !label.is_empty());
                }
                _ if arg.to_string_lossy().starts_with('-') => {}
                _ if launch.file.is_none() => {
                    let file = PathBuf::from(arg);
                    // The window goes on reading this file whatever becomes of the working directory, and messages name it.
                    launch.file = Some(std::path::absolute(&file).unwrap_or(file));
                }
                _ => {}
            }
        }
        launch
    }
}

fn program_name(program: &OsString) -> String {
    let name = Path::new(program).file_name().unwrap_or(program);
    name.to_string_lossy().into_owned()
}

impl SendTarget {
    /// The arguments with the message in the place of every `{text}`, and whether there was one. The program itself is
    /// never a place for it.
    pub fn args_with(&self, text: &str) -> (Vec<OsString>, bool) {
        let mut placed = false;
        let args = self
            .args
            .iter()
            .map(|arg| match arg.to_str() {
                Some(template) if template.contains(TEXT) => {
                    placed = true;
                    template.replace(TEXT, text).into()
                }
                _ => arg.clone(),
            })
            .collect();
        (args, placed)
    }

    /// Whether a shell would read the message with this command and run parts of it. Names from the diagram are in the
    /// message, so that would let a diagram run commands.
    ///
    /// The app itself uses no shell, but `{text}` can stand in the middle of a script, and some programs hand their
    /// arguments to a shell. This knows the usual ones. The message can always go to the standard input instead.
    pub fn hands_text_to_a_shell(&self) -> bool {
        self.args.iter().any(|arg| is_script_with_text(arg))
            || hands_on_to_a_shell(&self.program, &self.args, cfg!(windows))
    }

    pub fn info(&self) -> SendTargetInfo {
        SendTargetInfo {
            label: self.label.clone(),
            command: std::iter::once(&self.program)
                .chain(&self.args)
                .map(|arg| arg.to_string_lossy().into_owned())
                .collect(),
        }
    }
}

/// Whether `{text}` has more around it than the name of an option (`--message={text}`): the message would become a part of
/// some code, as in `sh -c "my-agent-cli '{text}'"`.
fn is_script_with_text(arg: &OsStr) -> bool {
    let arg = arg.to_string_lossy();
    let plain = |c: char| c.is_alphanumeric() || "-_=:/.,@+".contains(c);
    arg.contains(TEXT) && !arg.replace(TEXT, "").chars().all(plain)
}

/// Whether `program` hands the `{text}` in `args` on to a shell.
fn hands_on_to_a_shell(program: &OsStr, args: &[OsString], on_windows: bool) -> bool {
    let has_text = |arg: &OsString| arg.to_string_lossy().contains(TEXT);
    let Some(before) = args.iter().position(has_text).map(|at| &args[..at]) else {
        return false;
    };
    let name = Path::new(program).file_stem().unwrap_or_default();
    match &*name.to_string_lossy().to_ascii_lowercase() {
        // wt, the Windows Terminal, starts another command after every semicolon.
        "cmd" | "ssh" | "plink" | "wt" => true,
        // What comes first takes the rest: -File a script with its arguments, and -Command code.
        "powershell" | "pwsh" => !before
            .iter()
            .map(|arg| arg.to_string_lossy().to_ascii_lowercase())
            .find(|arg| arg.starts_with("-f") || arg.starts_with("-c"))
            .is_some_and(|arg| arg == "-file" || arg == "-f"),
        // The bash.exe that comes with Windows hands all its arguments to the shell of a WSL distribution.
        "bash" if on_windows => true,
        // The first argument that is no option is a script or its file, and what follows only its arguments.
        "sh" | "bash" | "dash" | "zsh" | "ksh" | "fish" => {
            before
                .iter()
                .all(|arg| arg.to_string_lossy().starts_with('-'))
                || before.iter().any(|arg| splits_its_arguments(arg))
        }
        "wsl" => match after_exec(args) {
            Some([program, args @ ..]) => hands_on_to_a_shell(program, args, false),
            _ => true,
        },
        _ => false,
    }
}

/// Whether a script uses its arguments without quotes right around them. A shell splits them at the blanks then, so that a
/// name in the diagram could add options to a command. Windows PowerShell 5.1 can make such a script out of a careful one:
/// it hands `'my-agent-cli "$1"'` over as `my-agent-cli $1`.
fn splits_its_arguments(script: &OsStr) -> bool {
    let rest = script
        .to_string_lossy()
        .replace("\"$1\"", "")
        .replace("\"$@\"", "");
    ["$1", "$@", "$*", "${1", "${@", "${*"]
        .iter()
        .any(|used| rest.contains(used))
}

/// The command that `wsl.exe` starts itself with these arguments, or `None` if the shell of the distribution gets it.
fn after_exec(args: &[OsString]) -> Option<&[OsString]> {
    let mut at = 0;
    loop {
        at += match &*args.get(at)?.to_string_lossy() {
            "-e" | "--exec" => return Some(&args[at + 1..]),
            "-d" | "--distribution" | "--distribution-id" | "-u" | "--user" | "--cd" => 2,
            "--system" | "~" => 1,
            _ => return None,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn launch(args: &[&str]) -> Launch {
        Launch::from_args(args.iter().map(OsString::from))
    }

    fn os(args: &[&str]) -> Vec<OsString> {
        args.iter().map(OsString::from).collect()
    }

    fn file_name(launch: &Launch) -> Option<&str> {
        launch.file.as_ref()?.file_name()?.to_str()
    }

    #[test]
    fn a_file_alone_has_no_send_command() {
        assert_eq!(launch(&[]), Launch::default());
        let opened = launch(&["diagram.pjpdjson"]);
        assert_eq!(file_name(&opened), Some("diagram.pjpdjson"));
        assert!(opened.file.as_ref().unwrap().is_absolute());
        assert_eq!(opened.send, None);
        // Unknown options are skipped, and only the first file counts, as before.
        let opened = launch(&["--unknown", "a.json", "b.json"]);
        assert_eq!(file_name(&opened), Some("a.json"));
    }

    #[test]
    fn everything_after_send_command_belongs_to_it() {
        let opened = launch(&[
            "a.json",
            "--send-label",
            "my agent",
            "--send-command",
            "my-agent-cli",
            "send",
            "--",
            "-x",
            "{text}",
            "--send-label",
            "not a label",
            "b.json",
        ]);
        assert_eq!(file_name(&opened), Some("a.json"));
        let send = opened.send.unwrap();
        assert_eq!(send.label, "my agent");
        assert_eq!(send.program, "my-agent-cli");
        assert_eq!(
            send.args,
            os(&[
                "send",
                "--",
                "-x",
                "{text}",
                "--send-label",
                "not a label",
                "b.json"
            ])
        );
    }

    #[test]
    fn a_file_after_send_command_is_not_opened() {
        let opened = launch(&["--send-command", "my-agent-cli", "notes.json"]);
        assert_eq!(opened.file, None);
        assert_eq!(opened.send.unwrap().args, os(&["notes.json"]));
        // The label's value is not taken for the file either.
        let opened = launch(&["--send-label", "x.json", "a.json"]);
        assert_eq!(file_name(&opened), Some("a.json"));
        assert_eq!(opened.send, None);
    }

    #[test]
    fn the_label_falls_back_to_the_name_of_the_program() {
        let program = if cfg!(windows) {
            r"C:\Program Files\tools\my-agent-cli.exe"
        } else {
            "/opt/tools/my-agent-cli.exe"
        };
        for label in [vec![], vec!["--send-label", "  "]] {
            let mut args = label.clone();
            args.extend(["--send-command", program]);
            assert_eq!(launch(&args).send.unwrap().label, "my-agent-cli.exe");
        }
    }

    #[test]
    fn incomplete_options_are_no_send_command() {
        assert_eq!(launch(&["--send-command"]).send, None);
        assert_eq!(launch(&["a.json", "--send-label"]).send, None);
    }

    #[test]
    fn the_text_takes_every_place_of_the_arguments_once() {
        let target = |args: &[&str]| SendTarget {
            label: String::new(),
            program: "{text}".into(),
            args: os(args),
        };
        let text = "1\n\"2\" {text} $HOME %PATH%";
        let (args, placed) =
            target(&["--to", "x", "--message={text}", "{text}{text}"]).args_with(text);
        assert!(placed);
        // As it is: nothing is quoted, expanded or replaced a second time.
        assert_eq!(
            args,
            os(&[
                "--to",
                "x",
                &format!("--message={text}"),
                &format!("{text}{text}")
            ])
        );
        // Only the program has it: the text goes to the standard input.
        let (args, placed) = target(&["{ text }", "text"]).args_with(text);
        assert!(!placed);
        assert_eq!(args, os(&["{ text }", "text"]));
    }

    #[test]
    fn a_text_that_a_shell_would_read_is_noticed() {
        let shell = |command: &str| {
            let mut words = split(command);
            let target = SendTarget {
                label: String::new(),
                program: words.remove(0),
                args: words,
            };
            target.hands_text_to_a_shell()
        };
        for command in [
            "wsl.exe | -- | my-agent-cli | send | {text}",
            "wsl | my-agent-cli | -e | {text}",
            "WSL.EXE | -d | Some Distro | --cd | ~ | my-agent-cli | {text}",
            "wsl.exe | -d | Some Distro | -e | ssh | host | my-agent-cli | {text}",
            "wsl.exe | -e | sh | -c | {text}",
            "ssh | host | my-agent-cli | send | {text}",
            "cmd.exe | /c | my-agent-cli | {text}",
            "wt.exe | my-agent-cli | {text}",
            "powershell.exe | -NoProfile | -Command | my-agent-cli | {text}",
            "powershell.exe | -c | my-agent-cli | -File | {text}",
            "pwsh | send.ps1 | {text}",
            "/bin/sh | -c | {text}",
            "fish | --command={text}",
            // A script, whatever runs it.
            "sh | -c | my-agent-cli '{text}'",
            "bash | -c | -l | my-agent-cli {text}",
            "wsl.exe | -e | bash | -lc | my-agent-cli send '{text}'",
            "docker | exec | box | sh | -c | my-agent-cli {text}",
            // A script that would take the message apart.
            "sh | -c | my-agent-cli send $1 | sh | {text}",
            "wsl.exe | -e | bash | -lc | my-agent-cli send $@ | _ | {text}",
            "python | -c | print('{text}')",
            "my-agent-cli | send;{text}",
        ] {
            assert!(shell(command), "{command}");
        }
        for command in [
            "my-agent-cli | send | -c | {text}",
            "my-agent-cli | --to=window:3 | --message={text}",
            "wsl.exe | -e | my-agent-cli | send | {text}",
            "wsl.exe | ~ | -d | Some Distro | -u | me | --exec | my-agent-cli | {text}",
            "wsl.exe | -e | bash | send.sh | {text}",
            "powershell.exe | -NoProfile | -File | send.ps1 | {text}",
            "sh | -c | my-agent-cli send \"$1\" | sh | {text}",
            "wsl.exe | -e | bash | -lc | ${HOME}/my-agent-cli send \"$@\" | _ | {text}",
            // On the standard input nothing is run.
            "wsl.exe | -- | my-agent-cli | send",
            "ssh | host | my-agent-cli | send",
            "bash | -c | my-agent-cli send",
        ] {
            assert!(!shell(command), "{command}");
        }
        for on_windows in [true, false] {
            let args = split("send.sh | {text}");
            let bash = OsStr::new("bash");
            assert_eq!(hands_on_to_a_shell(bash, &args, on_windows), on_windows);
        }
    }

    fn split(words: &str) -> Vec<OsString> {
        words.split(" | ").map(OsString::from).collect()
    }

    /// The shape that the desktop bridge of `index.html` reads (`scripts/fake-tauri.js` answers in it too).
    #[test]
    fn the_page_gets_the_label_and_the_whole_command() {
        let target = SendTarget {
            label: "my agent".into(),
            program: "my-agent-cli".into(),
            args: os(&["send", "{text}"]),
        };
        assert_eq!(
            serde_json::to_value(target.info()).unwrap(),
            serde_json::json!({"label": "my agent", "command": ["my-agent-cli", "send", "{text}"]})
        );
    }
}
