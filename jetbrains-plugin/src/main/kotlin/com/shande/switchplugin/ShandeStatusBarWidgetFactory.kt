package com.shande.switchplugin

import com.intellij.ide.BrowserUtil
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.ide.CopyPasteManager
import com.intellij.openapi.project.Project
import com.intellij.openapi.ui.popup.JBPopupFactory
import com.intellij.openapi.ui.popup.ListPopup
import com.intellij.openapi.ui.popup.PopupStep
import com.intellij.openapi.ui.popup.util.BaseListPopupStep
import com.intellij.openapi.wm.StatusBar
import com.intellij.openapi.wm.StatusBarWidget
import com.intellij.openapi.wm.StatusBarWidgetFactory
import com.intellij.openapi.wm.ToolWindowManager
import com.intellij.util.concurrency.AppExecutorUtil
import java.awt.datatransfer.StringSelection
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit

class ShandeStatusBarWidgetFactory : StatusBarWidgetFactory {
    override fun getId(): String = "ShandeSwitchStatusBar"
    override fun getDisplayName(): String = "Shande Switch"
    override fun isAvailable(project: Project): Boolean = true
    override fun createWidget(project: Project): StatusBarWidget = ShandeStatusBarWidget(project)
}

class ShandeStatusBarWidget(private val project: Project) : StatusBarWidget, StatusBarWidget.MultipleTextValuesPresentation {
    private var statusBar: StatusBar? = null
    private var poller: ScheduledFuture<*>? = null
    @Volatile
    private var cachedStatus = DaemonStatusSummary(false)

    override fun ID(): String = "ShandeSwitchStatusBar"
    override fun getPresentation(): StatusBarWidget.WidgetPresentation = this

    override fun install(statusBar: StatusBar) {
        this.statusBar = statusBar
        val daemon = DaemonService.getInstance()
        val appCfg = ShandeAppSettings.getInstance().state

        if (appCfg.autoStart) {
            ApplicationManager.getApplication().executeOnPooledThread {
                daemon.ensureRunning()
                refreshNow()
            }
        }

        poller = AppExecutorUtil.getAppScheduledExecutorService().scheduleWithFixedDelay(
            { refreshNow() },
            1,
            5,
            TimeUnit.SECONDS
        )
    }

    private fun refreshNow() {
        cachedStatus = DaemonService.getInstance().fetchStatus()
        statusBar?.updateWidget(ID())
    }

    override fun getSelectedValue(): String {
        val slug = ShandeProjectSettings.getInstance(project).state.profileSlug
        val st = cachedStatus
        if (!st.online) return "Shande: Offline"
        val tok = DaemonService.fmtTokens(st.todayTokens)
        val cost = DaemonService.fmtCost(st.todayCostUsd)
        val cache = (st.cacheHitRate * 100).toInt()
        return "⚡ $slug | $tok ($cost) | $cache%"
    }

    override fun getTooltipText(): String {
        val slug = ShandeProjectSettings.getInstance(project).state.profileSlug
        val st = cachedStatus
        return if (!st.online) {
            "Shande Switch: shande-core is offline. Click to start."
        } else {
            "Shande Switch v${st.version} | Project Profile: $slug | Today: ${st.todayRequests} reqs, ${DaemonService.fmtTokens(st.todayTokens)} tok, ${DaemonService.fmtCost(st.todayCostUsd)}"
        }
    }

    override fun getPopup(): ListPopup {
        val slug = ShandeProjectSettings.getInstance(project).state.profileSlug
        val injectOn = ShandeAppSettings.getInstance().state.injectTerminalEnv
        val items = listOf(
            "Open Shande Switch Tool Window",
            "Open Full-Screen DevTools in Browser",
            "Switch Project Profile (current: $slug)",
            "Terminal Auto-Injection: ${if (injectOn) "ON" else "OFF"} (toggle)",
            "Copy Project .env Snippet",
            "Start / Reconnect shande-core"
        )
        return JBPopupFactory.getInstance().createListPopup(object : BaseListPopupStep<String>("Shande Switch", items) {
            override fun onChosen(selectedValue: String?, finalChoice: Boolean): PopupStep<*>? {
                val daemon = DaemonService.getInstance()
                when (selectedValue) {
                    items[0] -> ToolWindowManager.getInstance(project).getToolWindow("Shande Switch")?.show()
                    items[1] -> ApplicationManager.getApplication().executeOnPooledThread {
                        daemon.ensureRunning()
                        BrowserUtil.browse(daemon.baseUrl())
                    }
                    items[2] -> return doFinalStep {
                        SwitchProfileAction.showProfilePicker(project) { refreshNow() }
                    }
                    items[3] -> {
                        val s = ShandeAppSettings.getInstance().state
                        s.injectTerminalEnv = !s.injectTerminalEnv
                    }
                    items[4] -> {
                        val base = daemon.baseUrl()
                        val vKey = "sk-shande-$slug"
                        val snippet = """
                            ANTHROPIC_BASE_URL=$base/p/$slug/anthropic
                            ANTHROPIC_API_KEY=$vKey
                            ANTHROPIC_AUTH_TOKEN=$vKey
                            OPENAI_BASE_URL=$base/p/$slug/openai/v1
                            OPENAI_API_KEY=$vKey
                        """.trimIndent()
                        CopyPasteManager.getInstance().setContents(StringSelection(snippet))
                    }
                    items[5] -> ApplicationManager.getApplication().executeOnPooledThread {
                        daemon.ensureRunning()
                        refreshNow()
                    }
                }
                return FINAL_CHOICE
            }
        })
    }

    override fun dispose() {
        poller?.cancel(true)
    }
}
