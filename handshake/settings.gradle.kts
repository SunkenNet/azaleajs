rootProject.name = "azaleajs-handshake-build"

dependencyResolutionManagement {
    repositories {
        mavenCentral()
        maven("https://repo.papermc.io/repository/maven-public/")
    }
}

include("core", "velocity")
