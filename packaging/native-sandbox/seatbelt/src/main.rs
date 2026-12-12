// The core owns the write end of stdin. EOF also covers abrupt core exit.
use procage::native::{Cage, Grants};
use procage::policy::{AbsPath, presets};
use std::io::{self, Read};
use std::process::{Command, Stdio};
use std::sync::mpsc;
use std::time::Duration;

fn run() -> Result<i32, Box<dyn std::error::Error>> {
    let mut args = std::env::args_os().skip(1);
    let path = std::path::PathBuf::from(args.next().ok_or("missing workspace")?);
    let script = args.next().ok_or("missing script")?;
    let workspace = AbsPath::new(path.to_str().ok_or("invalid path")?)?;
    let cage = Cage::new(&presets::agent_workspace::v3(&workspace))?;
    let mut shell = Command::new("/bin/bash");
    shell.current_dir(&path)
        .env_clear()
        .env("PATH", "/usr/bin:/bin:/usr/sbin:/sbin")
        .env("HOME", &path)
        .args(["--noprofile", "--norc", "-c"])
        .arg(script)
        .stdin(Stdio::null());
    let mut child = cage.spawn(&mut shell, &Grants::new())?;
    let (tx, rx) = mpsc::channel();
    std::thread::spawn(move || {
        let _ = io::stdin().read(&mut [0u8; 1]);
        let _ = tx.send(());
    });
    loop {
        if let Some(status) = child.try_wait()? {
            child.kill_all()?;
            return Ok(status.code().unwrap_or(128));
        }
        if !matches!(
            rx.recv_timeout(Duration::from_millis(25)),
            Err(mpsc::RecvTimeoutError::Timeout)
        ) {
            child.kill_all()?;
            return Ok(125);
        }
    }
}

fn main() {
    std::process::exit(run().unwrap_or_else(|error| {
        eprintln!("Seatbelt supervisor failed: {error}");
        125
    }));
}
