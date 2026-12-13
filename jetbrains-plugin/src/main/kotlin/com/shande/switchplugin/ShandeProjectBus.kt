package com.shande.switchplugin

import com.intellij.openapi.components.Service
import com.intellij.openapi.project.Project
import java.util.concurrent.CopyOnWriteArrayList

@Service(Service.Level.PROJECT)
class ShandeProjectBus {
    private val listeners = CopyOnWriteArrayList<() -> Unit>()

    fun addListener(fn: () -> Unit) {
        listeners.add(fn)
    }

    fun removeListener(fn: () -> Unit) {
        listeners.remove(fn)
    }

    fun notifyRefresh() {
        for (fn in listeners) {
            runCatching { fn() }
        }
    }

    companion object {
        fun getInstance(project: Project): ShandeProjectBus =
            project.getService(ShandeProjectBus::class.java)
    }
}
