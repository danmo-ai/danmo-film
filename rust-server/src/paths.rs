use std::path::PathBuf;

pub fn user_data_dir() -> PathBuf {
    if let Ok(path) = std::env::var("DANMO_FILM_USER_DATA_DIR") {
        return PathBuf::from(path);
    }
    home().join(".danmo-film")
}

pub fn workspace_dir() -> PathBuf {
    if let Ok(path) = std::env::var("DANMO_FILM_WORKSPACE") {
        return PathBuf::from(path);
    }
    let cwd = std::env::current_dir().unwrap_or_else(|_| PathBuf::from("."));
    if cwd.file_name().and_then(|name| name.to_str()) == Some("rust-server") {
        return cwd.parent().unwrap_or(&cwd).join("db");
    }
    cwd.join("db")
}

pub fn settings_file() -> PathBuf {
    user_data_dir().join("config").join("settings.json")
}

pub fn catalog_cache_dir() -> PathBuf {
    if let Ok(path) = std::env::var("FILM_CATALOG_CACHE") {
        return PathBuf::from(path);
    }
    home()
        .join(".danmo-film")
        .join("cache")
        .join("models-dev-v2")
}

pub fn film_db() -> PathBuf {
    workspace_dir().join("film.db")
}

pub fn assets_root() -> PathBuf {
    workspace_dir().join("assets")
}

pub fn library_root() -> PathBuf {
    workspace_dir().join("library")
}

pub fn authoring_dir() -> PathBuf {
    workspace_dir().join("authoring")
}

pub fn adopt_authoring_dir() {
    let next = authoring_dir();
    let previous = workspace_dir().join("route-t");
    if previous.is_dir() && !next.exists() {
        let _ = std::fs::rename(previous, next);
    }
}

fn home() -> PathBuf {
    std::env::var_os("HOME")
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("."))
}

/// Points the process at a throwaway workspace. Every test that reads or writes
/// the library holds one, because the variable is shared by the whole process.
#[cfg(test)]
pub struct TestWorkspace {
    pub dir: tempfile::TempDir,
    previous: Option<std::ffi::OsString>,
    _lock: std::sync::MutexGuard<'static, ()>,
}

#[cfg(test)]
impl TestWorkspace {
    pub fn new() -> Self {
        static LOCK: std::sync::Mutex<()> = std::sync::Mutex::new(());
        let lock = LOCK
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner);
        let dir = tempfile::tempdir().expect("temp workspace");
        let previous = std::env::var_os("DANMO_FILM_WORKSPACE");
        std::env::set_var("DANMO_FILM_WORKSPACE", dir.path());
        Self {
            dir,
            previous,
            _lock: lock,
        }
    }
}

#[cfg(test)]
impl Drop for TestWorkspace {
    fn drop(&mut self) {
        match self.previous.take() {
            Some(value) => std::env::set_var("DANMO_FILM_WORKSPACE", value),
            None => std::env::remove_var("DANMO_FILM_WORKSPACE"),
        }
    }
}
