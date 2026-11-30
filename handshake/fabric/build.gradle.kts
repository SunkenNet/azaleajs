plugins {
    id("net.fabricmc.fabric-loom")
}

// The mod on a vanilla server: Fabric's loader and these mixins, no Fabric API.
val minecraftVersion = "26.3"
val loaderVersion = "0.20.1"

base {
    archivesName = "azaleajs-handshake-fabric"
}

dependencies {
    minecraft("com.mojang:minecraft:$minecraftVersion")
    implementation("net.fabricmc:fabric-loader:$loaderVersion")

    implementation(project(":core"))
    include(project(":core"))
}

tasks.withType<JavaCompile>().configureEach {
    options.release = 25
    // Mixin's annotation processor reports options it does not use.
    options.compilerArgs.add("-Xlint:-options")
}

tasks.processResources {
    val version = project.version.toString()
    inputs.property("version", version)
    filesMatching("fabric.mod.json") {
        expand("version" to version)
    }
}
