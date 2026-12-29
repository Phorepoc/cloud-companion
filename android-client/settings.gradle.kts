// SPDX-License-Identifier: AGPL-3.0-only
pluginManagement {
    repositories {
        google {
            content {
                includeGroupByRegex("com\\.android.*")
                includeGroupByRegex("com\\.google.*")
                includeGroupByRegex("androidx.*")
            }
        }
        // Google's mirror of Maven Central first: Maven Central itself answers 429 (too many requests) to GitHub's
        // shared runners. Maven Central stays as the fallback.
        maven("https://maven-central.storage-download.googleapis.com/maven2/") { name = "MavenCentralMirror" }
        mavenCentral()
        gradlePluginPortal()
    }
}
dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        maven("https://maven-central.storage-download.googleapis.com/maven2/") { name = "MavenCentralMirror" }
        mavenCentral()
        // Etesian's shared UI libraries (github.com/Etesian-design/android-ui). GitHub Packages wants a token even for
        // public packages: GITHUB_PACKAGES_TOKEN (classic, read:packages), or a workflow's own GITHUB_TOKEN.
        maven {
            url = uri("https://maven.pkg.github.com/Etesian-design/android-ui")
            credentials {
                username = System.getenv("GITHUB_ACTOR") ?: "token"
                password = System.getenv("GITHUB_PACKAGES_TOKEN") ?: System.getenv("GITHUB_TOKEN")
            }
            content { includeGroup("com.bompotis.etesian") }
        }
    }
}

rootProject.name = "Cloud Companion"
include(":app")

// Working on the UI libraries too: with a checkout of android-ui beside this repository (or -PuiDir=...), its sources are
// built in place of the published packages. Without one, the published version in gradle/libs.versions.toml is used.
val uiDir = file(providers.gradleProperty("uiDir").orNull ?: "../../etesian-android-ui")
if (providers.gradleProperty("publishedUi").orNull == null && File(uiDir, "settings.gradle.kts").exists()) {
    includeBuild(uiDir) {
        dependencySubstitution {
            substitute(module("com.bompotis.etesian:ui-toolbar")).using(project(":toolbar"))
            substitute(module("com.bompotis.etesian:ui-controls")).using(project(":controls"))
            substitute(module("com.bompotis.etesian:ui-fastscroll")).using(project(":fastscroll"))
        }
    }
}
