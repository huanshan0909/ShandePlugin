import org.jetbrains.intellij.platform.gradle.TestFrameworkType

plugins {
    id("java")
    id("org.jetbrains.kotlin.jvm") version "2.0.21"
    id("org.jetbrains.intellij.platform") version "2.2.1"
}

group = "com.shande"
version = "0.1.0"

repositories {
    mavenCentral()
    intellijPlatform {
        defaultRepositories()
    }
}

kotlin {
    jvmToolchain(21)
}

dependencies {
    intellijPlatform {
        val localIde = providers.gradleProperty("localIdePath").orNull
        if (!localIde.isNullOrBlank()) {
            local(localIde)
        } else {
            pycharmCommunity("2025.1")
        }
        bundledPlugin("org.jetbrains.plugins.terminal")
        pluginVerifier()
        zipSigner()
        testFramework(TestFrameworkType.Platform)
    }
}

intellijPlatform {
    pluginConfiguration {
        id = "com.shande.switch"
        name = "Shande Switch"
        version = project.version.toString()
        description = """
            All-in-one Multi-API Router, Failover Manager & DevTools-grade Token/Session Inspector
            for Claude Code, Codex, and custom Python/AI API workflows.
        """.trimIndent()
        ideaVersion {
            sinceBuild = "242"
            untilBuild = provider { null }
        }
    }
    buildSearchableOptions = false
}

tasks {
    prepareSandbox {
        val coreExe = rootProject.file("../core/shande-core.exe")
        if (coreExe.exists()) {
            from(coreExe) {
                into("${pluginName.get()}/bin/win32-x64")
            }
        }
    }
}
