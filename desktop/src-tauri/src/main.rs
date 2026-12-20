#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod backend;
mod config;

use std::fs;
use std::io::Write;
use std::path::PathBuf;
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;
use std::time::Duration;

use tauri::menu::{CheckMenuItem, Menu, MenuItem, PredefinedMenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::{AppHandle, Manager, RunEvent, Url, WebviewUrl, WebviewWindowBuilder, Wry};

use backend::{backend_ready, pick_port, spawn_backend, stop_backend, BackendProc};
use config::DesktopConfig;

const MAIN_WINDOW: &str = "main";
const PAGE_INIT_SCRIPT: &str = include_str!("../../src/desktop-init.js");

#[derive(Default)]
struct AppState {
    backend: Mutex<Option<BackendProc>>,
    cfg: Mutex<Option<DesktopConfig>>,
    last_error: Mutex<Option<String>>,
    config_error: Mutex<Option<String>>,
    starting: AtomicBool,
    quitting: AtomicBool,
    tray_available: AtomicBool,
    household_initialized: AtomicBool,
}

fn desktop_log(app: &AppHandle, message: &str) {
    eprintln!("[desktop] {message}");
    let data_dir = app
        .state::<AppState>()
        .cfg
        .lock()
        .unwrap()
        .as_ref()
        .map(|cfg| cfg.data_dir.clone())
        .unwrap_or_else(config::default_data_dir);
    let dir = PathBuf::from(data_dir).join("logs");
    if fs::create_dir_all(&dir).is_err() {
        return;
    }
    let ts = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0);
    if let Ok(mut file) = fs::OpenOptions::new()
        .create(true)
        .append(true)
        .open(dir.join("desktop.log"))
    {
        let _ = writeln!(file, "{ts} {message}");
    }
}

fn show_main(app: &AppHandle) {
    if let Some(window) = app.get_webview_window(MAIN_WINDOW) {
        let _ = window.show();
        let _ = window.unminimize();
        let _ = window.set_focus();
    }
}

fn open_external_url(url: &str) {
    if !(url.starts_with("http://")
        || url.starts_with("https://")
        || url.starts_with("mailto:")
        || url.starts_with("tel:"))
    {
        return;
    }
    #[cfg(windows)]
    let mut cmd = {
        let mut cmd = Command::new("rundll32.exe");
        cmd.args(["url.dll,FileProtocolHandler", url]);
        cmd
    };
    #[cfg(target_os = "macos")]
    let mut cmd = {
        let mut cmd = Command::new("open");
        cmd.arg(url);
        cmd
    };
    #[cfg(all(unix, not(target_os = "macos")))]
    let mut cmd = {
        let mut cmd = Command::new("xdg-open");
        cmd.arg(url);
        cmd
    };
    let _ = cmd
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn();
}

fn open_data_dir(app: &AppHandle) {
    let data_dir = app
        .state::<AppState>()
        .cfg
        .lock()
        .unwrap()
        .as_ref()
        .map(|cfg| cfg.data_dir.clone())
        .unwrap_or_else(config::default_data_dir);
    let _ = fs::create_dir_all(&data_dir);
    #[cfg(windows)]
    let mut cmd = {
        let mut cmd = Command::new("explorer");
        cmd.arg(&data_dir);
        cmd
    };
    #[cfg(target_os = "macos")]
    let mut cmd = {
        let mut cmd = Command::new("open");
        cmd.arg(&data_dir);
        cmd
    };
    #[cfg(all(unix, not(target_os = "macos")))]
    let mut cmd = {
        let mut cmd = Command::new("xdg-open");
        cmd.arg(&data_dir);
        cmd
    };
    let _ = cmd
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn();
}

fn apply_autostart(app: &AppHandle, enable: bool) {
    use tauri_plugin_autostart::ManagerExt;
    let manager = app.autolaunch();
    let result = if enable {
        manager.enable()
    } else {
        manager.disable()
    };
    if let Err(err) = result {
        desktop_log(app, &format!("设置开机自启失败: {err}"));
    }
}

fn navigate_to_backend(app: &AppHandle, port: u16) {
    if let Some(window) = app.get_webview_window(MAIN_WINDOW) {
        if let Ok(url) = Url::parse(&format!("http://127.0.0.1:{port}/")) {
            let _ = window.navigate(url);
        }
        let _ = window.show();
        let _ = window.unminimize();
        let _ = window.set_focus();
    }
}

fn is_allowed_url(app: &AppHandle, url: &Url) -> bool {
    if matches!(url.scheme(), "tauri" | "asset" | "about" | "blob" | "data") {
        return true;
    }
    let host = url.host_str().unwrap_or("").to_ascii_lowercase();
    if host == "tauri.localhost" {
        return true;
    }
    if !matches!(host.as_str(), "127.0.0.1" | "localhost" | "::1" | "[::1]") {
        return false;
    }
    let state = app.state::<AppState>();
    let guard = state.backend.lock().unwrap();
    guard
        .as_ref()
        .map(|backend| url.port_or_known_default() == Some(backend.port))
        .unwrap_or(false)
}

fn open_in_browser(app: &AppHandle) {
    let port = app
        .state::<AppState>()
        .backend
        .lock()
        .unwrap()
        .as_ref()
        .map(|backend| backend.port);
    if let Some(port) = port {
        open_external_url(&format!("http://127.0.0.1:{port}/"));
    }
}

fn quit_app(app: &AppHandle) {
    let state = app.state::<AppState>();
    state.quitting.store(true, Ordering::SeqCst);
    let backend = state.backend.lock().unwrap().take();
    if let Some(mut backend) = backend {
        stop_backend(&mut backend);
    }
    app.exit(0);
}

fn start_backend_blocking(app: &AppHandle) -> Result<u16, String> {
    let state = app.state::<AppState>();
    if state.starting.swap(true, Ordering::SeqCst) {
        return Err("服务正在启动中".into());
    }
    let result: Result<u16, String> = (|| {
        let cfg = state
            .cfg
            .lock()
            .unwrap()
            .clone()
            .ok_or_else(|| "尚未完成初始设置".to_string())?;
        {
            let old = state.backend.lock().unwrap().take();
            if let Some(mut old) = old {
                stop_backend(&mut old);
            }
        }
        let want_lan = cfg.lan && state.household_initialized.load(Ordering::SeqCst);
        let mut port = pick_port(cfg.port, want_lan);
        let mut proc_ = spawn_backend(app, &cfg, port, want_lan)?;
        let initialized = backend::household_initialized(port).unwrap_or(false);
        state
            .household_initialized
            .store(initialized, Ordering::SeqCst);
        if cfg.lan && initialized && !want_lan {
            desktop_log(app, "家庭已初始化，切换到局域网监听");
            stop_backend(&mut proc_);
            port = pick_port(cfg.port, true);
            proc_ = spawn_backend(app, &cfg, port, true)?;
        } else if (!cfg.lan || !initialized) && want_lan {
            desktop_log(app, "家庭尚未初始化，回退到本机监听");
            stop_backend(&mut proc_);
            port = pick_port(cfg.port, false);
            proc_ = spawn_backend(app, &cfg, port, false)?;
        }
        *state.backend.lock().unwrap() = Some(proc_);
        navigate_to_backend(app, port);
        Ok(port)
    })();
    match &result {
        Ok(_) => {
            *state.last_error.lock().unwrap() = None;
        }
        Err(err) => {
            *state.last_error.lock().unwrap() = Some(err.clone());
            desktop_log(app, &format!("启动后端失败: {err}"));
        }
    }
    state.starting.store(false, Ordering::SeqCst);
    result
}

fn spawn_start_thread(app: &AppHandle) {
    let handle = app.clone();
    std::thread::spawn(move || {
        let _ = start_backend_blocking(&handle);
    });
}

fn start_monitor(app: AppHandle) {
    std::thread::spawn(move || {
        let mut failures = 0u32;
        loop {
            std::thread::sleep(Duration::from_secs(5));
            let state = app.state::<AppState>();
            if state.quitting.load(Ordering::SeqCst) {
                return;
            }
            if state.starting.load(Ordering::SeqCst) {
                continue;
            }
            let (port, lan) = {
                let guard = state.backend.lock().unwrap();
                match guard.as_ref() {
                    Some(backend) => (Some(backend.port), backend.lan),
                    None => (None, false),
                }
            };
            let cfg_lan = state
                .cfg
                .lock()
                .unwrap()
                .as_ref()
                .map(|cfg| cfg.lan)
                .unwrap_or(false);
            let Some(port) = port else {
                failures = 0;
                continue;
            };
            if cfg_lan
                && !lan
                && !state.household_initialized.load(Ordering::SeqCst)
                && backend::household_initialized(port).unwrap_or(false)
            {
                state.household_initialized.store(true, Ordering::SeqCst);
                desktop_log(&app, "检测到家庭初始化完成，重新启动并开放局域网");
                spawn_start_thread(&app);
                continue;
            }
            if backend_ready(port) {
                failures = 0;
                continue;
            }
            failures += 1;
            if failures < 2 {
                continue;
            }
            failures = 0;
            desktop_log(&app, "后端健康检查失败，正在重启");
            spawn_start_thread(&app);
        }
    });
}

fn build_tray_menu(app: &AppHandle) -> tauri::Result<Menu<Wry>> {
    let cfg = app.state::<AppState>().cfg.lock().unwrap().clone();
    let lan = cfg.as_ref().map(|c| c.lan).unwrap_or(true);
    let autostart = cfg.as_ref().map(|c| c.autostart).unwrap_or(false);
    let open = MenuItem::with_id(app, "open", "打开主界面", true, None::<&str>)?;
    let browser = MenuItem::with_id(app, "browser", "在浏览器打开", true, None::<&str>)?;
    let data = MenuItem::with_id(app, "open_data", "打开数据目录", true, None::<&str>)?;
    let sep1 = PredefinedMenuItem::separator(app)?;
    let lan_item =
        CheckMenuItem::with_id(app, "toggle_lan", "允许局域网访问", true, lan, None::<&str>)?;
    let autostart_item = CheckMenuItem::with_id(
        app,
        "toggle_autostart",
        "开机自动启动",
        true,
        autostart,
        None::<&str>,
    )?;
    let sep2 = PredefinedMenuItem::separator(app)?;
    let restart = MenuItem::with_id(app, "restart", "重启服务", true, None::<&str>)?;
    let quit = MenuItem::with_id(app, "quit", "退出", true, None::<&str>)?;
    Menu::with_items(
        app,
        &[
            &open,
            &browser,
            &data,
            &sep1,
            &lan_item,
            &autostart_item,
            &sep2,
            &restart,
            &quit,
        ],
    )
}

fn refresh_tray(app: &AppHandle) {
    if let Some(tray) = app.tray_by_id("main") {
        match build_tray_menu(app) {
            Ok(menu) => {
                let _ = tray.set_menu(Some(menu));
            }
            Err(err) => desktop_log(app, &format!("刷新托盘菜单失败: {err}")),
        }
    }
}

fn toggle_option(app: &AppHandle, key: &str) {
    let state = app.state::<AppState>();
    let snapshot = {
        let mut guard = state.cfg.lock().unwrap();
        let Some(cfg) = guard.as_mut() else {
            return;
        };
        match key {
            "lan" => cfg.lan = !cfg.lan,
            "autostart" => cfg.autostart = !cfg.autostart,
            _ => return,
        }
        cfg.clone()
    };
    if let Err(err) = config::save(app, &snapshot) {
        desktop_log(app, &format!("保存桌面选项失败: {err}"));
    }
    *state.cfg.lock().unwrap() = Some(snapshot.clone());
    match key {
        "autostart" => apply_autostart(app, snapshot.autostart),
        "lan" => spawn_start_thread(app),
        _ => {}
    }
    refresh_tray(app);
}

fn build_tray(app: &AppHandle) -> tauri::Result<()> {
    let menu = build_tray_menu(app)?;
    let mut builder = TrayIconBuilder::with_id("main")
        .tooltip("朝夕")
        .menu(&menu)
        .show_menu_on_left_click(false)
        .on_tray_icon_event(|tray, event| {
            let activate = matches!(
                event,
                TrayIconEvent::Click {
                    button: MouseButton::Left,
                    button_state: MouseButtonState::Up,
                    ..
                } | TrayIconEvent::DoubleClick {
                    button: MouseButton::Left,
                    ..
                }
            );
            if activate {
                show_main(tray.app_handle());
            }
        })
        .on_menu_event(|app, event| match event.id.as_ref() {
            "open" => show_main(app),
            "browser" => open_in_browser(app),
            "open_data" => open_data_dir(app),
            "toggle_lan" => toggle_option(app, "lan"),
            "toggle_autostart" => toggle_option(app, "autostart"),
            "restart" => spawn_start_thread(app),
            "quit" => quit_app(app),
            _ => {}
        });
    if let Some(icon) = app.default_window_icon() {
        builder = builder.icon(icon.clone());
    }
    builder.build(app)?;
    Ok(())
}

#[cfg(target_os = "macos")]
fn install_menu(app: &AppHandle) -> tauri::Result<()> {
    use tauri::menu::{MenuBuilder, MenuItemBuilder, SubmenuBuilder};
    let open = MenuItemBuilder::with_id("menu_open", "打开主界面").build(app)?;
    let data = MenuItemBuilder::with_id("menu_open_data", "打开数据目录").build(app)?;
    let restart = MenuItemBuilder::with_id("menu_restart", "重启服务").build(app)?;
    let quit = PredefinedMenuItem::quit(app, Some("退出朝夕"))?;
    let app_menu = SubmenuBuilder::new(app, "朝夕")
        .item(&open)
        .item(&data)
        .item(&restart)
        .separator()
        .item(&quit)
        .build()?;
    let edit = SubmenuBuilder::new(app, "编辑")
        .undo()
        .redo()
        .separator()
        .cut()
        .copy()
        .paste()
        .select_all()
        .build()?;
    let menu = MenuBuilder::new(app)
        .item(&app_menu)
        .item(&edit)
        .build()?;
    app.set_menu(menu)?;
    Ok(())
}

fn handle_menu_event(app: &AppHandle, id: &str) {
    match id {
        "menu_open" => show_main(app),
        "menu_open_data" => open_data_dir(app),
        "menu_restart" => spawn_start_thread(app),
        _ => {}
    }
}

#[tauri::command]
fn get_bootstrap(app: AppHandle) -> serde_json::Value {
    let state = app.state::<AppState>();
    let cfg = state.cfg.lock().unwrap().clone();
    let (running, port) = {
        let guard = state.backend.lock().unwrap();
        (guard.is_some(), guard.as_ref().map(|b| b.port))
    };
    let error = state.last_error.lock().unwrap().clone();
    let config_error = state.config_error.lock().unwrap().clone();
    serde_json::json!({
        "configured": cfg.is_some(),
        "dataDir": cfg.as_ref().map(|c| c.data_dir.clone()).unwrap_or_else(config::default_data_dir),
        "port": cfg.as_ref().map(|c| c.port).unwrap_or(config::DEFAULT_PORT),
        "lan": cfg.as_ref().map(|c| c.lan).unwrap_or(true),
        "autostart": cfg.as_ref().map(|c| c.autostart).unwrap_or(false),
        "running": running,
        "webPort": port,
        "error": error,
        "configError": config_error,
    })
}

#[tauri::command]
fn get_status(app: AppHandle) -> serde_json::Value {
    let state = app.state::<AppState>();
    let (running, port) = {
        let guard = state.backend.lock().unwrap();
        (guard.is_some(), guard.as_ref().map(|b| b.port))
    };
    serde_json::json!({
        "running": running,
        "webPort": port,
        "error": state.last_error.lock().unwrap().clone(),
    })
}

#[tauri::command]
fn save_setup(
    app: AppHandle,
    data_dir: String,
    port: u16,
    lan: bool,
    autostart: bool,
) -> Result<(), String> {
    let data_dir = data_dir.trim().to_string();
    if data_dir.is_empty() {
        return Err("数据目录不能为空".into());
    }
    config::ensure_writable_dir(&data_dir)?;
    let cfg = DesktopConfig {
        data_dir,
        port: if port == 0 {
            config::DEFAULT_PORT
        } else {
            port
        },
        lan,
        autostart,
    };
    config::save(&app, &cfg)?;
    let state = app.state::<AppState>();
    *state.cfg.lock().unwrap() = Some(cfg.clone());
    *state.config_error.lock().unwrap() = None;
    state.household_initialized.store(false, Ordering::SeqCst);
    apply_autostart(&app, cfg.autostart);
    refresh_tray(&app);
    spawn_start_thread(&app);
    Ok(())
}

#[tauri::command]
fn restart_backend(app: AppHandle) -> Result<(), String> {
    spawn_start_thread(&app);
    Ok(())
}

#[tauri::command]
fn quit_app_command(app: AppHandle) {
    quit_app(&app);
}

fn main() {
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, _args, _cwd| {
            show_main(app);
        }))
        .plugin(tauri_plugin_autostart::init(
            tauri_plugin_autostart::MacosLauncher::LaunchAgent,
            None,
        ))
        .manage(AppState::default())
        .invoke_handler(tauri::generate_handler![
            get_bootstrap,
            get_status,
            save_setup,
            restart_backend,
            quit_app_command
        ])
        .setup(|app| {
            let handle = app.handle().clone();
            let nav_app = handle.clone();
            let nav_app_nav = handle.clone();
            let window = WebviewWindowBuilder::new(app, MAIN_WINDOW, WebviewUrl::App("index.html".into()))
                .title("朝夕")
                .inner_size(1280.0, 860.0)
                .min_inner_size(960.0, 640.0)
                .visible(false)
                .center()
                .resizable(true)
                .initialization_script(PAGE_INIT_SCRIPT)
                .on_new_window(move |url, _features| {
                    if is_allowed_url(&nav_app, &url) {
                        if let Some(win) = nav_app.get_webview_window(MAIN_WINDOW) {
                            let _ = win.navigate(url);
                            let _ = win.show();
                            let _ = win.set_focus();
                        }
                    } else {
                        open_external_url(url.as_str());
                    }
                    tauri::webview::NewWindowResponse::Deny
                })
                .on_navigation(move |url| {
                    if is_allowed_url(&nav_app_nav, url) {
                        return true;
                    }
                    let scheme = url.scheme();
                    if matches!(scheme, "http" | "https" | "mailto" | "tel" | "sms") {
                        open_external_url(url.as_str());
                    }
                    false
                })
                .build()?;

            let loaded = match config::load(&handle) {
                Ok(value) => value,
                Err(err) => {
                    desktop_log(&handle, &format!("读取配置失败: {err}"));
                    *handle.state::<AppState>().config_error.lock().unwrap() = Some(err);
                    None
                }
            };
            *handle.state::<AppState>().cfg.lock().unwrap() = loaded.clone();
            if let Some(cfg) = loaded.as_ref() {
                apply_autostart(&handle, cfg.autostart);
            }
            let tray_ok = match build_tray(&handle) {
                Ok(()) => true,
                Err(err) => {
                    desktop_log(&handle, &format!("托盘不可用: {err}"));
                    false
                }
            };
            handle
                .state::<AppState>()
                .tray_available
                .store(tray_ok, Ordering::SeqCst);
            #[cfg(target_os = "macos")]
            if let Err(err) = install_menu(&handle) {
                desktop_log(&handle, &format!("菜单安装失败: {err}"));
            }
            let _ = window.show();
            if loaded.is_some() {
                spawn_start_thread(&handle);
            }
            start_monitor(handle);
            Ok(())
        })
        .on_menu_event(|app, event| handle_menu_event(app, &event.id().0))
        .on_window_event(|window, event| {
            if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                if window.label() != MAIN_WINDOW {
                    return;
                }
                let app = window.app_handle();
                let tray_available = app.state::<AppState>().tray_available.load(Ordering::SeqCst);
                api.prevent_close();
                if tray_available {
                    let _ = window.hide();
                } else {
                    quit_app(app);
                }
            }
        })
        .build(tauri::generate_context!())
        .expect("error while building MyMoments desktop")
        .run(|app, event| {
            #[cfg(target_os = "macos")]
            if let RunEvent::Reopen {
                has_visible_windows,
                ..
            } = &event
            {
                if !*has_visible_windows {
                    show_main(app);
                }
                return;
            }
            if let RunEvent::Exit = event {
                let state = app.state::<AppState>();
                let backend = state.backend.lock().unwrap().take();
                if let Some(mut backend) = backend {
                    stop_backend(&mut backend);
                }
            }
        });
}
