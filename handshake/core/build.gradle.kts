plugins {
    `java-library`
    `maven-publish`
}

base {
    archivesName = "azaleajs-handshake"
}

java {
    withSourcesJar()
    withJavadocJar()
}

tasks.withType<JavaCompile>().configureEach {
    options.release = 17
}

tasks.javadoc {
    (options as StandardJavadocDocletOptions).addStringOption("Xdoclint:all,-missing", "-quiet")
}

dependencies {
    testImplementation(platform("org.junit:junit-bom:6.1.3"))
    testImplementation("org.junit.jupiter:junit-jupiter")
    testImplementation("org.assertj:assertj-core:3.27.6")
    testImplementation("com.google.code.gson:gson:2.13.2")
    testRuntimeOnly("org.junit.platform:junit-platform-launcher")
}

val goldenFile = rootProject.layout.projectDirectory.file("../crates/azaleajs-handshake/golden/handshake.json")

tasks.test {
    systemProperty("azaleajs.golden", goldenFile.asFile.absolutePath)
    inputs.file(goldenFile)
}

tasks.register<JavaExec>("goldenVectors") {
    group = "verification"
    description = "Writes the shared golden vectors that the Rust crate and this library test against."
    classpath = sourceSets["test"].runtimeClasspath
    mainClass = "dev.azaleajs.handshake.HandshakeVectors"
    args(goldenFile.asFile.absolutePath)
}

publishing {
    publications {
        create<MavenPublication>("maven") {
            artifactId = "azaleajs-handshake"
            from(components["java"])
        }
    }
}
