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
