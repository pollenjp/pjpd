//! Hands the messages of the send box to the command that the app was started with ([`SendTarget`]).
//!
//! The command is started without a shell, so that nothing in a message is expanded or split, and without a console window.
//! It gets the message in the place of `{text}` in its arguments, or on its standard input when no argument has one.

use std::io::{ErrorKind, Read, Write};
use std::path::Path;
use std::process::{Child, Command, Stdio};
use std::sync::{mpsc, Arc, Mutex};
use std::time::{Duration, Instant};

use serde::Serialize;

use crate::launch::SendTarget;

/// How long a send may take. It is generous because a command that types into a terminal may first wait until the user has
/// finished typing there.
pub const TIMEOUT: Duration = Duration::from_secs(90);

/// How many bytes of the command's output are kept: its end, where the reason of a failure usually is.
const OUTPUT_LIMIT: usize = 4000;

/// What became of a message.
#[derive(Debug, PartialEq, Eq, Serialize)]
#[serde(tag = "state", rename_all = "camelCase")]
pub enum SendOutcome {
    Sent,
    /// The command did not start.
    NotStarted {
        error: String,
    },
    /// The command ended with another exit code than 0 (`None`: a signal ended it).
    Failed {
        code: Option<i32>,
        output: String,
    },
    /// The command took too long and was stopped. The message may have arrived all the same.
    TimedOut {
        seconds: u64,
        output: String,
    },
}

/// Starts the command of `target` with `text` and waits for its end. Blocks for up to `timeout`.
pub fn send(target: &SendTarget, text: &str, timeout: Duration) -> SendOutcome {
    if target.hands_text_to_a_shell() {
        return SendOutcome::NotStarted {
            error: format!(
                "{}: a shell would read the message with this command and could run parts of it. Without {{text}} in its \
                 arguments, the command gets the message on its standard input. As an argument, {{text}} has to stand \
                 alone and must not reach a shell (that takes -e for wsl.exe, and -File for PowerShell).",
                target.program.to_string_lossy()
            ),
        };
    }
    let text = clean(text);
    let (args, placed) = target.args_with(&text);
    let mut command = Command::new(&target.program);
    command
        .args(args)
        .stdin(if placed {
            Stdio::null()
        } else {
            Stdio::piped()
        })
        .stdout(Stdio::piped())
        .stderr(Stdio::piped());
    without_window(&mut command);
    // wsl.exe writes its own errors in UTF-16 otherwise.
    #[cfg(windows)]
    command.env("WSL_UTF8", "1");
    // See `Group`.
    #[cfg(unix)]
    std::os::unix::process::CommandExt::process_group(&mut command, 0);
    let mut child = match command.spawn() {
        Ok(child) => child,
        Err(e) => {
            return SendOutcome::NotStarted {
                error: start_error(&target.program, placed, &e),
            }
        }
    };
    let group = Group::of(&child);

    // Each stream gets a thread, so that neither a command that does not read nor one that says a lot holds up the wait.
    if let Some(mut stdin) = child.stdin.take() {
        std::thread::spawn(move || stdin.write_all(text.as_bytes()));
    }
    let stdout = child.stdout.take().map(Tail::of);
    let stderr = child.stderr.take().map(Tail::of);

    let end = Instant::now() + timeout;
    let status = loop {
        match child.try_wait() {
            Ok(Some(status)) => break Some(status),
            Ok(None) if Instant::now() < end => std::thread::sleep(Duration::from_millis(20)),
            _ => {
                group.stop();
                let _ = child.kill();
                let _ = child.wait();
                break None;
            }
        }
    };
    if status.is_some_and(|status| status.success()) {
        return SendOutcome::Sent;
    }
    let output = [stderr, stdout]
        .into_iter()
        .flatten()
        .map(Tail::text)
        .find(|text| !text.is_empty())
        .unwrap_or_default();
    match status {
        Some(status) => SendOutcome::Failed {
            code: status.code(),
            output,
        },
        None => SendOutcome::TimedOut {
            seconds: timeout.as_secs(),
            output,
        },
    }
}

fn without_window(command: &mut Command) {
    #[cfg(windows)]
    std::os::windows::process::CommandExt::creation_flags(
        command,
        windows_sys::Win32::System::Threading::CREATE_NO_WINDOW,
    );
    #[cfg(not(windows))]
    let _ = command;
}

/// The command and the programs that it starts, to stop them together. A `.cmd` file, for example, is run by `cmd.exe`, and
/// the tool itself is a child of that one: it would go on and deliver a message that was reported as stopped.
///
/// On Windows this is a job object. What a program in it starts is in it, too, and closing it stops nothing.
#[cfg(windows)]
struct Group(windows_sys::Win32::Foundation::HANDLE);

#[cfg(windows)]
impl Group {
    fn of(child: &Child) -> Self {
        use windows_sys::Win32::System::JobObjects::{
            AssignProcessToJobObject, CreateJobObjectW, JobObjectExtendedLimitInformation,
            SetInformationJobObject, JOBOBJECT_EXTENDED_LIMIT_INFORMATION,
            JOB_OBJECT_LIMIT_BREAKAWAY_OK,
        };
        let mut limits = JOBOBJECT_EXTENDED_LIMIT_INFORMATION::default();
        // A program that starts one to outlive it may ask Windows to keep that one out of the job. Without this it fails.
        limits.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_BREAKAWAY_OK;
        // SAFETY: `limits` has the size given and outlives the call, and the handle of `child` is open. Where Windows makes
        // no job (null), the other calls fail, and only the command itself can be stopped.
        unsafe {
            let job = CreateJobObjectW(std::ptr::null(), std::ptr::null());
            SetInformationJobObject(
                job,
                JobObjectExtendedLimitInformation,
                std::ptr::from_ref(&limits).cast(),
                std::mem::size_of_val(&limits) as u32,
            );
            AssignProcessToJobObject(job, std::os::windows::io::AsRawHandle::as_raw_handle(child));
            Self(job)
        }
    }

    fn stop(&self) {
        // SAFETY: the job stays open until `self` is dropped.
        unsafe { windows_sys::Win32::System::JobObjects::TerminateJobObject(self.0, 1) };
    }
}

#[cfg(windows)]
impl Drop for Group {
    fn drop(&mut self) {
        // SAFETY: nothing else has this handle.
        unsafe { windows_sys::Win32::Foundation::CloseHandle(self.0) };
    }
}

/// See above. Elsewhere it is a process group, which the command was started in.
#[cfg(not(windows))]
struct Group(u32);

#[cfg(not(windows))]
impl Group {
    fn of(child: &Child) -> Self {
        Self(child.id())
    }

    fn stop(&self) {
        // The standard library sends no signals to groups.
        let _ = Command::new("kill")
            .args(["-s", "KILL", "--", &format!("-{}", self.0)])
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .status();
    }
}

/// Keeps line breaks (as `\n`) and tabs, and drops every other control character: the text may end up typed into a terminal,
/// where an escape sequence that came along in a pasted text could press keys.
fn clean(text: &str) -> String {
    text.replace("\r\n", "\n")
        .replace('\r', "\n")
        .chars()
        .filter(|c| matches!(c, '\n' | '\t') || !c.is_control())
        .collect()
}

fn start_error(program: &std::ffi::OsStr, placed: bool, e: &std::io::Error) -> String {
    let batch_file = Path::new(program)
        .extension()
        .is_some_and(|ext| ext.eq_ignore_ascii_case("cmd") || ext.eq_ignore_ascii_case("bat"));
    let program = program.to_string_lossy();
    // cmd.exe ends a command at a line break, so the standard library refuses such arguments, and every message has some.
    if placed && batch_file && e.kind() == ErrorKind::InvalidInput {
        return format!(
            "{program}: a .cmd or .bat file cannot take a text with line breaks as an argument. \
             Without {{text}} in its arguments it gets the text on its standard input."
        );
    }
    format!("{program}: {e}")
}

/// The end of what a stream says, read on a thread of its own.
struct Tail {
    said: Arc<Mutex<Said>>,
    closed: mpsc::Receiver<()>,
}

#[derive(Default)]
struct Said {
    bytes: Vec<u8>,
    /// Whether the start is missing, maybe from the middle of a character.
    cut: bool,
}

impl Tail {
    fn of(mut stream: impl Read + Send + 'static) -> Self {
        let said = Arc::new(Mutex::new(Said::default()));
        let (closed_tx, closed) = mpsc::channel();
        let kept = Arc::clone(&said);
        std::thread::spawn(move || {
            let mut chunk = [0; 4096];
            loop {
                match stream.read(&mut chunk) {
                    Ok(0) => break,
                    Ok(n) => {
                        let mut kept = kept.lock().unwrap();
                        kept.bytes.extend_from_slice(&chunk[..n]);
                        let extra = kept.bytes.len().saturating_sub(OUTPUT_LIMIT);
                        kept.bytes.drain(..extra);
                        kept.cut |= extra > 0;
                    }
                    Err(e) if e.kind() == ErrorKind::Interrupted => {}
                    Err(_) => break,
                }
            }
            let _ = closed_tx.send(());
        });
        Self { said, closed }
    }

    /// What was said so far. Waits only a moment for the end of the stream, because a program that the command has left
    /// running can hold it open.
    fn text(self) -> String {
        let _ = self.closed.recv_timeout(Duration::from_millis(500));
        let said = self.said.lock().unwrap();
        clean(&decode(&said.bytes, said.cut)).trim().to_string()
    }
}

/// Reads output as UTF-8 or else, on Windows, in the code page of the console, which older programs write in.
fn decode(bytes: &[u8], cut: bool) -> String {
    let rest_of_a_character = |b: &&u8| cut && **b & 0xc0 == 0x80;
    let start = bytes.iter().take(3).take_while(rest_of_a_character).count();
    if let Ok(text) = std::str::from_utf8(&bytes[start..]) {
        return text.to_string();
    }
    #[cfg(windows)]
    if let Some(text) = from_code_page(bytes, windows_sys::Win32::Globalization::CP_OEMCP) {
        return text;
    }
    String::from_utf8_lossy(bytes).into_owned()
}

#[cfg(windows)]
fn from_code_page(bytes: &[u8], code_page: u32) -> Option<String> {
    use windows_sys::Win32::Globalization::MultiByteToWideChar;

    let len = i32::try_from(bytes.len()).ok()?;
    // No code page needs more UTF-16 units than bytes.
    let mut wide = vec![0u16; bytes.len()];
    // SAFETY: both buffers have the length given and outlive the call.
    let written =
        unsafe { MultiByteToWideChar(code_page, 0, bytes.as_ptr(), len, wide.as_mut_ptr(), len) };
    let written = usize::try_from(written).ok().filter(|n| *n > 0)?;
    Some(String::from_utf16_lossy(&wide[..written]))
}

#[cfg(test)]
pub mod tests {
    use super::*;
    use crate::testing::TempDir;
    use serde_json::{json, Value};
    use std::ffi::OsString;
    use std::fs;
    use std::io::{stderr, stdin, stdout};

    const STAND_IN: &str = "send::tests::stand_in";

    /// A send target whose program is this test binary, running [`stand_in`] with `args`.
    pub fn stand_in_target(args: &[&str]) -> SendTarget {
        // After "--", the test harness takes no argument for an option of its own.
        let run = ["--ignored", "--exact", "--nocapture", "--", STAND_IN];
        SendTarget {
            label: "stand-in".into(),
            program: std::env::current_exe().unwrap().into(),
            args: run.iter().chain(args).map(OsString::from).collect(),
        }
    }

    fn send_to(args: &[&str], text: &str) -> SendOutcome {
        send(&stand_in_target(args), text, Duration::from_secs(30))
    }

    pub fn recorded(file: &Path) -> Value {
        serde_json::from_str(&fs::read_to_string(file).unwrap()).unwrap()
    }

    /// Not a test: the program that the tests start as the send command. Its first argument says what it does.
    #[test]
    #[ignore = "started by the other tests as the send command"]
    fn stand_in() {
        let all: Vec<String> = std::env::args().collect();
        let Some(at) = all.iter().position(|a| a == STAND_IN) else {
            return;
        };
        let args: Vec<&str> = all[at + 1..].iter().map(String::as_str).collect();
        // Starts this program again, with other arguments.
        let start = |args: &[&str]| {
            let mut command = Command::new(std::env::current_exe().unwrap());
            command.args(&all[1..=at]).args(args).spawn().unwrap()
        };
        match args[..] {
            // record <file> …: writes the arguments after <file> and the standard input into it.
            ["record", file, ..] => {
                let mut input = String::new();
                stdin().read_to_string(&mut input).unwrap();
                fs::write(file, json!({"args": args[2..], "stdin": input}).to_string()).unwrap();
            }
            ["fail"] => {
                println!("on standard output");
                eprintln!("no such agent: 図の相手がいません\u{1b}[0m");
                std::process::exit(3);
            }
            ["fail-on-stdout"] => {
                println!("said on standard output");
                std::process::exit(4);
            }
            ["flood"] => {
                for _ in 0..3000 {
                    let line = [b'x'; 100];
                    stdout().write_all(&line).unwrap();
                    stderr().write_all(&line).unwrap();
                }
                eprintln!("\nthe end");
                std::process::exit(5);
            }
            ["ignore-input"] => std::process::exit(0),
            // late <file>: writes <file> after two seconds, unless it is stopped before.
            ["late", file] => {
                eprintln!("waiting");
                std::thread::sleep(Duration::from_secs(2));
                fs::write(file, "").unwrap();
            }
            // leave-running: ends at once, while a program that it started keeps its streams open.
            ["leave-running"] => {
                start(&["linger"]);
                eprintln!("left something running");
                std::process::exit(6);
            }
            ["linger"] => std::thread::sleep(Duration::from_secs(5)),
            // orphan <file>: waits, while `late <file>` runs, whose starter has already ended.
            ["orphan", file] => {
                start(&["pass-on", file]).wait().unwrap();
                std::thread::sleep(Duration::from_secs(5));
            }
            ["pass-on", file] => {
                start(&["late", file]);
                std::process::exit(0);
            }
            _ => {}
        }
    }

    const TEXT: &str =
        "[pJPD] line 1\n\n\"quoted\" 'x' $HOME %PATH% `ls` {text} C:\\dir\\ & | > 図 🎉\ttab";

    #[test]
    fn the_text_replaces_its_place_in_the_arguments_untouched() {
        let dir = TempDir::new("send_args");
        let file = dir.path().join("got.json");
        let out = file.to_str().unwrap();
        assert_eq!(
            send_to(
                &["record", out, "to me", "{text}", "--message={text}"],
                TEXT
            ),
            SendOutcome::Sent
        );
        assert_eq!(
            recorded(&file),
            json!({"args": ["to me", TEXT, format!("--message={TEXT}")], "stdin": ""})
        );
    }

    #[test]
    fn without_a_place_the_text_goes_to_the_standard_input() {
        let dir = TempDir::new("send_stdin");
        let file = dir.path().join("got.json");
        assert_eq!(
            send_to(&["record", file.to_str().unwrap(), "to me"], TEXT),
            SendOutcome::Sent
        );
        assert_eq!(recorded(&file), json!({"args": ["to me"], "stdin": TEXT}));
    }

    #[test]
    fn control_characters_do_not_go_out() {
        assert_eq!(
            clean("a\r\nb\rc\td\u{1b}[201~e\u{0}f\u{7f}g\u{9b}h\u{8}"),
            "a\nb\nc\td[201~efgh"
        );
    }

    #[test]
    fn a_failure_reports_the_exit_code_and_what_the_command_said() {
        assert_eq!(
            send_to(&["fail"], "x"),
            SendOutcome::Failed {
                code: Some(3),
                output: "no such agent: 図の相手がいません[0m".into()
            }
        );
        match send_to(&["fail-on-stdout"], "x") {
            SendOutcome::Failed {
                code: Some(4),
                output,
            } => assert!(output.ends_with("said on standard output"), "{output}"),
            other => panic!("{other:?}"),
        }
    }

    #[test]
    fn a_command_that_says_a_lot_or_does_not_read_does_not_get_stuck() {
        match send_to(&["flood"], "x") {
            SendOutcome::Failed {
                code: Some(5),
                output,
            } => {
                assert!(output.ends_with("the end"), "{output}");
                assert!(output.len() <= OUTPUT_LIMIT);
            }
            other => panic!("{other:?}"),
        }
        let long = "long text ".repeat(200_000);
        assert_eq!(send_to(&["ignore-input"], &long), SendOutcome::Sent);
    }

    #[test]
    fn a_command_that_takes_too_long_is_stopped_with_all_that_it_started() {
        for what in ["late", "orphan"] {
            let dir = TempDir::new("send_late");
            let file = dir.path().join("late");
            let target = stand_in_target(&[what, file.to_str().unwrap()]);
            let outcome = send(&target, "x", Duration::from_secs(1));
            assert_eq!(
                outcome,
                SendOutcome::TimedOut {
                    seconds: 1,
                    output: "waiting".into()
                }
            );
            std::thread::sleep(Duration::from_secs(2));
            assert!(!file.exists(), "{what} went on after it was stopped");
        }
    }

    /// The tool behind a .cmd file is stopped with it.
    #[cfg(windows)]
    #[test]
    fn stopping_a_batch_file_stops_what_it_started() {
        let dir = TempDir::new("send_late_batch");
        let file = dir.path().join("late");
        let batch = dir.path().join("agent.cmd");
        let stand_in = std::env::current_exe().unwrap();
        fs::write(
            &batch,
            format!(
                "@\"{}\" --ignored --exact --nocapture -- {STAND_IN} late \"{}\"\r\n",
                stand_in.display(),
                file.display()
            ),
        )
        .unwrap();
        let target = SendTarget {
            label: String::new(),
            program: batch.into(),
            args: vec![],
        };
        match send(&target, "x", Duration::from_secs(1)) {
            SendOutcome::TimedOut { seconds: 1, output } => assert_eq!(output, "waiting"),
            other => panic!("{other:?}"),
        }
        std::thread::sleep(Duration::from_secs(2));
        assert!(!file.exists(), "the tool went on after it was stopped");
    }

    #[test]
    fn a_text_that_a_shell_would_run_does_not_go_out() {
        let target = SendTarget {
            label: String::new(),
            program: "wsl.exe".into(),
            args: vec!["--".into(), "echo".into(), "{text}".into()],
        };
        match send(&target, "x", TIMEOUT) {
            SendOutcome::NotStarted { error } => assert!(error.contains("shell"), "{error}"),
            other => panic!("{other:?}"),
        }
    }

    #[test]
    fn a_program_that_the_command_leaves_running_does_not_hold_up_the_report() {
        let start = Instant::now();
        assert_eq!(
            send_to(&["leave-running"], "x"),
            SendOutcome::Failed {
                code: Some(6),
                output: "left something running".into()
            }
        );
        assert!(start.elapsed() < Duration::from_secs(4));
    }

    #[test]
    fn a_program_that_is_not_there_is_reported() {
        let target = SendTarget {
            label: String::new(),
            program: "no-such-program-for-pjpd".into(),
            args: vec!["{text}".into()],
        };
        match send(&target, "x", Duration::from_secs(5)) {
            SendOutcome::NotStarted { error } => {
                assert!(error.starts_with("no-such-program-for-pjpd: "), "{error}");
            }
            other => panic!("{other:?}"),
        }
    }

    /// A .cmd file (how many command line tools are installed) can only get the text on its standard input.
    #[cfg(windows)]
    #[test]
    fn a_batch_file_gets_the_text_on_its_standard_input() {
        let dir = TempDir::new("send_batch");
        let batch = dir.path().join("my agent.cmd");
        fs::write(&batch, "@findstr \"^\" > \"%~dp0got.txt\"\r\n").unwrap();
        let target = |args: Vec<OsString>| SendTarget {
            label: String::new(),
            program: batch.clone().into(),
            args,
        };
        let text = "[pJPD] line 1\n& calc.exe %PATH% \"x\"\n";
        match send(&target(vec!["{text}".into()]), text, TIMEOUT) {
            SendOutcome::NotStarted { error } => assert!(error.contains("{text}"), "{error}"),
            other => panic!("{other:?}"),
        }
        assert_eq!(send(&target(vec![]), text, TIMEOUT), SendOutcome::Sent);
        let got = fs::read_to_string(dir.path().join("got.txt")).unwrap();
        assert_eq!(got.replace("\r\n", "\n"), text);
    }

    #[test]
    fn output_is_read_as_utf8_even_when_its_start_is_cut() {
        assert_eq!(decode("図の相手".as_bytes(), false), "図の相手");
        assert_eq!(decode(&"図の相手".as_bytes()[1..], true), "の相手");
        assert_eq!(decode(b"", false), "");
    }

    #[cfg(windows)]
    #[test]
    fn other_output_is_read_in_a_code_page() {
        // "見つかりません" in Shift_JIS, code page 932.
        let bytes = [
            0x8c, 0xa9, 0x82, 0xc2, 0x82, 0xa9, 0x82, 0xe8, 0x82, 0xdc, 0x82, 0xb9, 0x82, 0xf1,
        ];
        assert_eq!(from_code_page(&bytes, 932).unwrap(), "見つかりません");
        // "失敗s": its first bytes look like the rest of a character in UTF-8, but nothing was cut off.
        let bytes = [0x8e, 0xb8, 0x94, 0x73, b's'];
        assert_eq!(from_code_page(&bytes, 932).unwrap(), "失敗s");
        assert_ne!(decode(&bytes, false), "ss");
    }

    /// The shapes that the desktop bridge of `index.html` reads (`scripts/fake-tauri.js` answers in them too).
    #[test]
    fn the_page_gets_these_outcomes() {
        let json_of = |outcome: SendOutcome| serde_json::to_value(outcome).unwrap();
        assert_eq!(json_of(SendOutcome::Sent), json!({"state": "sent"}));
        assert_eq!(
            json_of(SendOutcome::NotStarted { error: "e".into() }),
            json!({"state": "notStarted", "error": "e"})
        );
        assert_eq!(
            json_of(SendOutcome::Failed {
                code: Some(3),
                output: "o".into()
            }),
            json!({"state": "failed", "code": 3, "output": "o"})
        );
        assert_eq!(
            json_of(SendOutcome::TimedOut {
                seconds: 90,
                output: String::new()
            }),
            json!({"state": "timedOut", "seconds": 90, "output": ""})
        );
    }
}
