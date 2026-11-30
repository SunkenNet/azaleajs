//! Bakes in what the update check needs: the target triple (which release asset is this build's) and the GitHub
//! repository the releases come from (the package's `repository`, or `AZALEAJS_REPO=owner/name` at build time).

fn main() {
    let target = std::env::var("TARGET").expect("cargo sets TARGET for build scripts");
    println!("cargo:rustc-env=AZALEAJS_TARGET={target}");

    let repository = std::env::var("CARGO_PKG_REPOSITORY").unwrap_or_default();
    let repo = std::env::var("AZALEAJS_REPO")
        .ok()
        .filter(|repo| !repo.is_empty())
        .unwrap_or_else(|| repository.trim_end_matches('/').trim_start_matches("https://github.com/").to_owned());
    println!("cargo:rustc-env=AZALEAJS_REPO={repo}");
    println!("cargo:rerun-if-env-changed=AZALEAJS_REPO");
}
