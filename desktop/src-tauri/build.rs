fn main() {
    let attributes = tauri_build::Attributes::new().app_manifest(
        tauri_build::AppManifest::new().commands(&[
            "get_bootstrap",
            "get_status",
            "save_setup",
            "restart_backend",
            "quit_app_command",
        ]),
    );
    tauri_build::try_build(attributes).expect("failed to run tauri-build");
}
