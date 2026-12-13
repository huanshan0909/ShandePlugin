package com.shande.switchplugin

import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.components.PersistentStateComponent
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.State
import com.intellij.openapi.components.Storage
import com.intellij.openapi.project.Project
import java.util.Locale

@Service(Service.Level.APP)
@State(name = "ShandeSwitchAppSettings", storages = [Storage("shande-switch.xml")])
class ShandeAppSettings : PersistentStateComponent<ShandeAppSettings.State> {
    data class State(
        var host: String = "127.0.0.1",
        var port: Int = 18765,
        var autoStart: Boolean = true,
        var injectTerminalEnv: Boolean = false,
        var language: String = if (Locale.getDefault().language.equals("zh", ignoreCase = true)) "zh" else "en",
        var customBinaryPath: String = ""
    )

    private var myState = State()

    override fun getState(): State = myState

    override fun loadState(state: State) {
        myState = state
    }

    val baseUrl: String
        get() = "http://${myState.host}:${myState.port}"

    companion object {
        fun getInstance(): ShandeAppSettings =
            ApplicationManager.getApplication().getService(ShandeAppSettings::class.java)
    }
}

@Service(Service.Level.PROJECT)
@State(name = "ShandeSwitchProjectSettings", storages = [Storage("shande-switch-project.xml")])
class ShandeProjectSettings : PersistentStateComponent<ShandeProjectSettings.State> {
    data class State(
        var profileSlug: String = "default"
    )

    private var myState = State()

    override fun getState(): State = myState

    override fun loadState(state: State) {
        myState = state
    }

    companion object {
        fun getInstance(project: Project): ShandeProjectSettings =
            project.getService(ShandeProjectSettings::class.java)
    }
}
