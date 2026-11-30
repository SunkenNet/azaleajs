plugins {
    id("com.gradleup.shadow")
}

// Compiled against the Paper API only: the server internals the plugin needs (the login listener, the packets, the
// channel hook) are looked up by reflection when it enables (LoginBridge), so a Paper build that moved them makes the
// plugin refuse to start instead of failing to load.
val paperApiVersion = "26.3.build.249-stable"
val nettyVersion = "4.2.20.Final"

base {
    archivesName = "azaleajs-handshake-paper"
}

tasks.withType<JavaCompile>().configureEach {
    options.release = 25
}

dependencies {
    compileOnly("io.papermc.paper:paper-api:$paperApiVersion")
    compileOnly("io.netty:netty-transport:$nettyVersion")
    compileOnly("io.netty:netty-common:$nettyVersion")

    implementation(project(":core"))
}

tasks.processResources {
    val version = project.version.toString()
    inputs.property("version", version)
    filesMatching("plugin.yml") {
        expand("version" to version)
    }
}

tasks.shadowJar {
    archiveClassifier = ""
    relocate("dev.azaleajs.handshake", "dev.azaleajs.handshake.paper.shaded") {
        exclude("dev.azaleajs.handshake.paper.**")
    }
}

tasks.jar {
    archiveClassifier = "plain"
}

tasks.build {
    dependsOn(tasks.shadowJar)
}
