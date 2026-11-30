plugins {
    id("com.gradleup.shadow")
}

val velocityVersion = "4.3.1"

base {
    archivesName = "azaleajs-handshake-velocity"
}

tasks.withType<JavaCompile>().configureEach {
    options.release = 25
}

// The plugin's version, for the @Plugin annotation (which needs a compile-time constant).
val generatedVersion = layout.buildDirectory.dir("generated/sources/version/java")
val writeVersion = tasks.register("writeVersion") {
    val version = project.version.toString()
    val out = generatedVersion
    inputs.property("version", version)
    outputs.dir(out)
    doLast {
        val file = out.get().file("dev/azaleajs/handshake/velocity/BuildInfo.java").asFile
        file.parentFile.mkdirs()
        file.writeText(
            "package dev.azaleajs.handshake.velocity;\n\n" +
                "/** Written by the build. */\n" +
                "final class BuildInfo {\n" +
                "    static final String VERSION = \"$version\";\n\n" +
                "    private BuildInfo() {}\n" +
                "}\n"
        )
    }
}

sourceSets.main {
    java.srcDir(writeVersion)
}

dependencies {
    compileOnly("com.velocitypowered:velocity-api:$velocityVersion")
    annotationProcessor("com.velocitypowered:velocity-api:$velocityVersion")

    implementation(project(":core"))
}

tasks.shadowJar {
    archiveClassifier = ""
    relocate("dev.azaleajs.handshake", "dev.azaleajs.handshake.velocity.shaded") {
        exclude("dev.azaleajs.handshake.velocity.**")
    }
}

tasks.jar {
    archiveClassifier = "plain"
}

tasks.build {
    dependsOn(tasks.shadowJar)
}
