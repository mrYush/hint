// The core owns the write end of stdin. EOF also covers abrupt core exit.
use procage::native::{Cage, Grants};
use procage::policy::{AbsPath, Access, FsRule, FsTarget, Policy, presets};
use std::ffi::OsStr;
use std::io::{self, Read};
use std::path::Path;
use std::process::{Command, Stdio};
use std::sync::mpsc;
use std::time::Duration;

fn prepare(job: &Path, script: &OsStr) -> Result<(Policy, Command), Box<dyn std::error::Error>> {
    let path = job.join("work");
    let scratch = job.join("scratch");
    let workspace = AbsPath::new(path.to_str().ok_or("invalid path")?)?;
    let home = AbsPath::new(scratch.to_str().ok_or("invalid scratch path")?)?;
    let mut policy = presets::agent_workspace::v3(&workspace);
    // The preset creates a private TMPDIR. Keep HOME outside the mirrored tree too.
    policy
        .fs
        .push(FsRule::new(Access::Write, FsTarget::Subpath(home)));
    let mut shell = Command::new("/bin/bash");
    shell.current_dir(&path)
        .env_clear()
        .env("PATH", "/usr/bin:/bin:/usr/sbin:/sbin")
        .env("HOME", &scratch)
        .args(["--noprofile", "--norc", "-c"])
        .arg(script)
        .stdin(Stdio::null());
    Ok((policy, shell))
}

fn run() -> Result<i32, Box<dyn std::error::Error>> {
    let mut args = std::env::args_os().skip(1);
    if args.next().as_deref() != Some(OsStr::new("--private-job")) || args.len() != 2 {
        return Err("expected --private-job, a job directory and a script".into());
    }
    let job = args.next().ok_or("missing job directory")?;
    let script = args.next().ok_or("missing script")?;
    let (policy, mut shell) = prepare(Path::new(&job), &script)?;
    let cage = Cage::new(&policy)?;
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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn home_is_private_and_only_work_is_mirrored() {
        let job = Path::new("/private/tmp/Hint Job");
        let (policy, shell) = prepare(job, OsStr::new("true")).unwrap();
        let home = shell.get_envs().find(|(k, _)| *k == "HOME").unwrap().1;
        assert_eq!(shell.get_current_dir(), Some(job.join("work").as_path()));
        assert_eq!(home, Some(job.join("scratch").as_os_str()));
        let mut expected =
            presets::agent_workspace::v3(&AbsPath::new("/private/tmp/Hint Job/work").unwrap());
        expected.fs.push(FsRule::new(
            Access::Write,
            FsTarget::Subpath(AbsPath::new("/private/tmp/Hint Job/scratch").unwrap()),
        ));
        assert_eq!(policy.fs, expected.fs);
        assert!(prepare(Path::new("relative"), OsStr::new("true")).is_err());
    }
}
