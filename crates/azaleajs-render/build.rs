//! Compiles `crates/azaleajs-shaders` to SPIR-V with rust-gpu when the `render`
//! feature is on. cargo-gpu-install installs (once) and uses the toolchain the
//! shader crate's spirv-std pins, independent of the workspace toolchain.
//! Without `render` this does nothing, so headless builds need no rust-gpu.

fn main() -> anyhow::Result<()> {
    #[cfg(feature = "render")]
    build_shaders()?;
    Ok(())
}

#[cfg(feature = "render")]
fn build_shaders() -> anyhow::Result<()> {
    use std::path::PathBuf;

    use cargo_gpu_install::{
        install::Install,
        spirv_builder::{Capability, ShaderPanicStrategy, SpirvMetadata},
    };

    let crate_path = PathBuf::from(std::env::var("CARGO_MANIFEST_DIR")?).join("../azaleajs-shaders");
    let crate_path = crate_path.canonicalize()?;

    let install = Install::from_shader_crate(crate_path.clone())
        .within_build_script()
        .run()?;
    let mut builder = install
        .to_spirv_builder(crate_path, "spirv-unknown-vulkan1.3")
        .capability(Capability::ImageQuery)
        .capability(Capability::RuntimeDescriptorArray);
    builder.build_script.defaults = true;
    builder.shader_panic_strategy = ShaderPanicStrategy::SilentExit;
    builder.spirv_metadata = SpirvMetadata::Full;

    let compile_result = builder.build()?;
    let spv_path = compile_result.module.unwrap_single();
    println!("cargo::rustc-env=SHADERS={}", spv_path.display());
    Ok(())
}
