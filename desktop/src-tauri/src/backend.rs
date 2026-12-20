use std::fs;
use std::io::{Read, Write};
use std::net::{SocketAddr, TcpListener, TcpStream};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};
use std::time::{Duration, Instant};

use serde_json::Value;
use tauri::{AppHandle, Manager};

use crate::config::DesktopConfig;

pub struct BackendProc {
    pub child: Child,
    pub port: u16,
    pub lan: bool,
}

pub fn backend_exe(app: &AppHandle) -> Option<PathBuf> {
    if let Ok(value) = std::env::var("MYMOMENTS_BACKEND_EXE") {
        let path = PathBuf::from(value);
        if path.is_file() {
            return Some(path);
        }
    }
    let exe = std::env::current_exe().ok()?;
    let dir = exe.parent()?.to_path_buf();
    let name = if cfg!(windows) {
        "mymoments-backend.exe"
    } else {
        "mymoments-backend"
    };
    let candidate = dir.join(name);
    if candidate.is_file() {
        return Some(candidate);
    }
    if let Ok(resource_dir) = app.path().resource_dir() {
        for candidate in [resource_dir.join(name), resource_dir.join("binaries").join(name)] {
            if candidate.is_file() {
                return Some(candidate);
            }
        }
    }
    None
}

pub fn pick_port(preferred: u16, lan: bool) -> u16 {
    let host = if lan { "0.0.0.0" } else { "127.0.0.1" };
    if preferred > 0 && TcpListener::bind((host, preferred)).is_ok() {
        return preferred;
    }
    TcpListener::bind((host, 0))
        .ok()
        .and_then(|listener| listener.local_addr().ok())
        .map(|addr| addr.port())
        .unwrap_or(preferred)
}

pub fn backend_ready(port: u16) -> bool {
    let addr = SocketAddr::from(([127, 0, 0, 1], port));
    let Ok(mut stream) = TcpStream::connect_timeout(&addr, Duration::from_secs(2)) else {
        return false;
    };
    let _ = stream.set_read_timeout(Some(Duration::from_secs(3)));
    let request = b"GET /readyz HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n";
    if stream.write_all(request).is_err() {
        return false;
    }
    let mut buf = [0u8; 16];
    match stream.read(&mut buf) {
        Ok(n) => n >= 12 && &buf[9..12] == b"200",
        Err(_) => false,
    }
}

fn http_get(port: u16, path: &str) -> Option<String> {
    let addr = SocketAddr::from(([127, 0, 0, 1], port));
    let mut stream = TcpStream::connect_timeout(&addr, Duration::from_secs(2)).ok()?;
    let _ = stream.set_read_timeout(Some(Duration::from_secs(3)));
    let request = format!("GET {path} HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n");
    stream.write_all(request.as_bytes()).ok()?;
    let mut response = String::new();
    stream.read_to_string(&mut response).ok()?;
    let (headers, body) = response.split_once("\r\n\r\n")?;
    if !headers.starts_with("HTTP/1.1 200") {
        return None;
    }
    Some(body.to_string())
}

pub fn household_initialized(port: u16) -> Option<bool> {
    let body = http_get(port, "/api/v1/bootstrap")?;
    if let Ok(value) = serde_json::from_str::<Value>(&body) {
        let needs_setup = value.get("needsSetup")?.as_bool()?;
        return Some(!needs_setup);
    }
    if body.contains("\"needsSetup\":false") {
        return Some(true);
    }
    if body.contains("\"needsSetup\":true") {
        return Some(false);
    }
    None
}

pub fn spawn_backend(
    app: &AppHandle,
    cfg: &DesktopConfig,
    port: u16,
    lan: bool,
) -> Result<BackendProc, String> {
    let exe = backend_exe(app).ok_or_else(|| {
        "找不到后端程序 mymoments-backend（安装不完整，或未设置 MYMOMENTS_BACKEND_EXE）".to_string()
    })?;
    let data_dir = PathBuf::from(&cfg.data_dir);
    let log_dir = data_dir.join("logs");
    fs::create_dir_all(&log_dir).map_err(|err| format!("创建日志目录失败: {err}"))?;
    let stdout = fs::File::create(log_dir.join("backend-stdout.log"))
        .map_err(|err| format!("打开后端日志失败: {err}"))?;
    let stderr = stdout.try_clone().map_err(|err| err.to_string())?;

    let host = if lan { "0.0.0.0" } else { "127.0.0.1" };
    let version = app.package_info().version.to_string();
    let mut cmd = Command::new(&exe);
    cmd.env("MYMOMENTS_ADDR", format!("{host}:{port}"))
        .env("MYMOMENTS_DATA_DIR", &cfg.data_dir)
        .env("MYMOMENTS_LOG_DIR", &log_dir)
        .env("MYMOMENTS_DEFAULT_TZ", "Asia/Shanghai")
        .env("MYMOMENTS_WEATHER_PROVIDER", "open-meteo")
        .env("MYMOMENTS_HOUSEHOLD_QUOTA", "1073741824")
        .env("MYMOMENTS_TRUST_PROXY", "false")
        .env("MYMOMENTS_VERSION", version)
        .stdin(Stdio::null())
        .stdout(Stdio::from(stdout))
        .stderr(Stdio::from(stderr));
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        cmd.creation_flags(CREATE_NO_WINDOW);
    }
    let mut child = cmd.spawn().map_err(|err| format!("启动后端失败: {err}"))?;

    let deadline = Instant::now() + Duration::from_secs(60);
    loop {
        if backend_ready(port) {
            return Ok(BackendProc { child, port, lan });
        }
        if let Ok(Some(status)) = child.try_wait() {
            return Err(format!(
                "后端进程提前退出（{status}），请查看 {}",
                log_dir.join("backend-stdout.log").display()
            ));
        }
        if Instant::now() > deadline {
            let _ = child.kill();
            let _ = child.wait();
            return Err(format!(
                "后端启动超时，请查看 {}",
                log_dir.join("backend-stdout.log").display()
            ));
        }
        std::thread::sleep(Duration::from_millis(200));
    }
}

pub fn stop_backend(proc_: &mut BackendProc) {
    let pid = proc_.child.id();
    #[cfg(unix)]
    unsafe {
        libc::kill(pid as i32, libc::SIGTERM);
    }
    #[cfg(windows)]
    {
        let _ = Command::new("taskkill")
            .args(["/PID", &pid.to_string(), "/T", "/F"])
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .status();
    }
    let deadline = Instant::now() + Duration::from_secs(12);
    while Instant::now() < deadline {
        if let Ok(Some(_)) = proc_.child.try_wait() {
            return;
        }
        std::thread::sleep(Duration::from_millis(150));
    }
    let _ = proc_.child.kill();
    let _ = proc_.child.wait();
}
