use serde::{Deserialize, Serialize};
use std::fs;
use std::path::PathBuf;
use std::time::{SystemTime, UNIX_EPOCH};
use tauri::{AppHandle, Manager};

pub const DEFAULT_PORT: u16 = 8080;

#[derive(Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DesktopConfig {
    pub data_dir: String,
    #[serde(default = "default_port")]
    pub port: u16,
    #[serde(default = "default_lan")]
    pub lan: bool,
    #[serde(default)]
    pub autostart: bool,
}

fn default_port() -> u16 {
    DEFAULT_PORT
}

fn default_lan() -> bool {
    true
}

impl DesktopConfig {
    pub fn new(data_dir: String) -> Self {
        Self {
            data_dir,
            port: DEFAULT_PORT,
            lan: true,
            autostart: false,
        }
    }
}

#[cfg(target_os = "macos")]
pub fn default_data_dir() -> String {
    let home = std::env::var("HOME").unwrap_or_default();
    format!("{home}/Library/Application Support/MyMoments")
}

#[cfg(target_os = "windows")]
pub fn default_data_dir() -> String {
    if let Ok(local) = std::env::var("LOCALAPPDATA") {
        if !local.trim().is_empty() {
            return format!("{local}\\MyMoments");
        }
    }
    let home = std::env::var("USERPROFILE").unwrap_or_default();
    format!("{home}\\MyMoments")
}

#[cfg(all(unix, not(target_os = "macos")))]
pub fn default_data_dir() -> String {
    match std::env::var("XDG_DATA_HOME") {
        Ok(value) if !value.trim().is_empty() => format!("{value}/MyMoments"),
        _ => {
            let home = std::env::var("HOME").unwrap_or_default();
            format!("{home}/.local/share/MyMoments")
        }
    }
}

fn config_path(app: &AppHandle) -> Result<PathBuf, String> {
    let dir = app
        .path()
        .app_config_dir()
        .map_err(|err| format!("无法定位配置目录: {err}"))?;
    Ok(dir.join("desktop.json"))
}

pub fn validate(cfg: &DesktopConfig) -> Result<(), String> {
    if cfg.data_dir.trim().is_empty() {
        return Err("数据目录为空".into());
    }
    if cfg.port == 0 {
        return Err("端口不能为 0".into());
    }
    Ok(())
}

pub fn ensure_writable_dir(path: &str) -> Result<(), String> {
    let dir = PathBuf::from(path);
    fs::create_dir_all(&dir).map_err(|err| format!("创建数据目录失败: {err}"))?;
    let probe = dir.join(format!(".mymoments-write-test-{}", std::process::id()));
    fs::write(&probe, b"ok").map_err(|err| format!("数据目录不可写: {err}"))?;
    let _ = fs::remove_file(&probe);
    Ok(())
}

fn backup_corrupt(path: &PathBuf) -> Result<PathBuf, String> {
    let ts = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0);
    let backup = path.with_file_name(format!("desktop.json.corrupt.{ts}"));
    fs::rename(path, &backup).map_err(|err| format!("备份损坏配置失败: {err}"))?;
    Ok(backup)
}

pub fn load(app: &AppHandle) -> Result<Option<DesktopConfig>, String> {
    let path = config_path(app)?;
    let mut loaded = if path.is_file() {
        let text = fs::read_to_string(&path).map_err(|err| format!("读取配置失败: {err}"))?;
        match serde_json::from_str::<DesktopConfig>(&text) {
            Ok(cfg) => {
                if let Err(err) = validate(&cfg) {
                    let backup = backup_corrupt(&path)?;
                    return Err(format!(
                        "配置文件内容无效（{err}），已备份为 {}，请重新设置。",
                        backup.display()
                    ));
                }
                Some(cfg)
            }
            Err(err) => {
                let backup = backup_corrupt(&path)?;
                return Err(format!(
                    "配置文件解析失败（{err}），已备份为 {}，请重新设置。",
                    backup.display()
                ));
            }
        }
    } else {
        None
    };
    let env_data = std::env::var("MYMOMENTS_DATA_DIR")
        .ok()
        .map(|value| value.trim().to_string())
        .filter(|value| !value.is_empty());
    if let Some(cfg) = loaded.as_mut() {
        if let Some(data_dir) = env_data {
            cfg.data_dir = data_dir;
        }
        if let Ok(value) = std::env::var("MYMOMENTS_PORT") {
            if let Ok(port) = value.trim().parse::<u16>() {
                if port > 0 {
                    cfg.port = port;
                }
            }
        }
    } else if let Some(data_dir) = env_data {
        let mut cfg = DesktopConfig::new(data_dir);
        if let Ok(value) = std::env::var("MYMOMENTS_PORT") {
            if let Ok(port) = value.trim().parse::<u16>() {
                if port > 0 {
                    cfg.port = port;
                }
            }
        }
        return Ok(Some(cfg));
    }
    Ok(loaded)
}

pub fn save(app: &AppHandle, cfg: &DesktopConfig) -> Result<(), String> {
    validate(cfg)?;
    let path = config_path(app)?;
    if let Some(dir) = path.parent() {
        fs::create_dir_all(dir).map_err(|err| format!("创建配置目录失败: {err}"))?;
    }
    let text = serde_json::to_string_pretty(cfg).map_err(|err| err.to_string())?;
    fs::write(&path, text).map_err(|err| format!("写入配置失败: {err}"))
}
