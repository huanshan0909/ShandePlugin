package com.shande.switchplugin

import com.intellij.openapi.project.Project
import org.jetbrains.plugins.terminal.LocalTerminalCustomizer

class ShandeTerminalCustomizer : LocalTerminalCustomizer() {
    override fun customizeCommandAndEnvironment(
        project: Project,
        workingDirectory: String?,
        command: Array<String>,
        envs: MutableMap<String, String>
    ): Array<String> {
        val appState = ShandeAppSettings.getInstance().state
        if (!appState.injectTerminalEnv) {
            return command
        }
        val base = appState.let { "http://${it.host}:${it.port}" }
        val profile = ShandeProjectSettings.getInstance(project).state.profileSlug.ifBlank { "default" }
        val vKey = "sk-shande-$profile"

        envs["ANTHROPIC_BASE_URL"] = "$base/p/$profile/anthropic"
        envs["ANTHROPIC_API_KEY"] = vKey
        envs["ANTHROPIC_AUTH_TOKEN"] = vKey
        envs["OPENAI_BASE_URL"] = "$base/p/$profile/openai/v1"
        envs["OPENAI_API_KEY"] = vKey
        envs["SHANDE_OPENAI_API_KEY"] = vKey
        return command
    }
}
