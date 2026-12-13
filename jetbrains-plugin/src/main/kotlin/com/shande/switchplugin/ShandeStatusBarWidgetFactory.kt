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
    @Volatile
    private var lastObservedDaemonProfile: String = ""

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
        if (project.isDisposed) return
        val next = DaemonService.getInstance().fetchStatus()
        cachedStatus = next
        // Sync back if user switched active_profile inside the JCEF sidebar dropdown
        if (next.online && next.activeProfile.isNotBlank()) {
            if (lastObservedDaemonProfile.isNotBlank() && next.activeProfile != lastObservedDaemonProfile) {
                ShandeProjectSettings.getInstance(project).state.profileSlug = next.activeProfile
            }
            lastObservedDaemonProfile = next.activeProfile
        }
        statusBar?.updateWidget(ID())
    }

    override fun getSelectedValue(): String {
        val slug = ShandeProjectSettings.getInstance(project).state.profileSlug
        val st = cachedStatus
        if (!st.online) return I18n.tr("Shande: 离线", "Shande: Offline")
        val tok = DaemonService.fmtTokens(st.todayTokens)
        val cost = DaemonService.fmtCost(st.todayCostUsd)
        val cache = (st.cacheHitRate * 100).toInt()
        return "⇄ $slug | $tok ($cost) | $cache%"
    }

    override fun getTooltipText(): String {
        val slug = ShandeProjectSettings.getInstance(project).state.profileSlug
        val st = cachedStatus
        return if (!st.online) {
            I18n.tr("Shande Switch：本地网关未启动，点击启动", "Shande Switch: shande-core is offline. Click to start.")
        } else {
            I18n.tr(
                "Shande Switch v${st.version} | 当前项目 Profile: $slug | 今日 ${st.todayRequests} 次请求 · ${DaemonService.fmtTokens(st.todayTokens)} tok · ${DaemonService.fmtCost(st.todayCostUsd)}",
                "Shande Switch v${st.version} | Project Profile: $slug | Today: ${st.todayRequests} reqs, ${DaemonService.fmtTokens(st.todayTokens)} tok, ${DaemonService.fmtCost(st.todayCostUsd)}"
            )
        }
    }

    override fun getPopup(): ListPopup {
        val slug = ShandeProjectSettings.getInstance(project).state.profileSlug
        val injectOn = ShandeAppSettings.getInstance().state.injectTerminalEnv
        val langLabel = if (I18n.isZh()) "中文 → English" else "English → 中文"
        val items = listOf(
            I18n.tr("打开 Shande Switch 控制台面板", "Open Shande Switch Tool Window"),
            I18n.tr("在浏览器全屏打开 Token 透视", "Open Full-Screen DevTools in Browser"),
            I18n.tr("切换当前项目 Profile（当前：$slug）", "Switch Project Profile (current: $slug)"),
            I18n.tr(
                "内置终端环境变量自动注入：${if (injectOn) "已开启" else "已关闭"}（点击切换）",
                "Terminal Auto-Injection: ${if (injectOn) "ON" else "OFF"} (toggle)"
            ),
            I18n.tr("复制当前项目 .env 环境变量", "Copy Project .env Snippet"),
            I18n.tr("切换界面语言（$langLabel）", "Switch Language ($langLabel)"),
            I18n.tr("启动 / 重连 shande-core 网关", "Start / Reconnect shande-core")
        )
        return JBPopupFactory.getInstance().createListPopup(object : BaseListPopupStep<String>("Shande Switch", items) {
            override fun onChosen(selectedValue: String?, finalChoice: Boolean): PopupStep<*>? {
                val daemon = DaemonService.getInstance()
                when (selectedValue) {
                    items[0] -> ToolWindowManager.getInstance(project).getToolWindow("Shande Switch")?.show()
                    items[1] -> ApplicationManager.getApplication().executeOnPooledThread {
                        daemon.ensureRunning()
                        BrowserUtil.browse("${daemon.baseUrl()}/?lang=${I18n.currentLang()}")
                    }
                    items[2] -> return doFinalStep {
                        SwitchProfileAction.showProfilePicker(project) {
                            ApplicationManager.getApplication().executeOnPooledThread { refreshNow() }
                        }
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
                    items[5] -> {
                        val s = ShandeAppSettings.getInstance().state
                        val next = if (s.language == "zh") "en" else "zh"
                        s.language = next
                        ApplicationManager.getApplication().executeOnPooledThread {
                            daemon.updateLanguage(next)
                            ShandeProjectBus.getInstance(project).notifyRefresh()
                            refreshNow()
                        }
                    }
                    items[6] -> ApplicationManager.getApplication().executeOnPooledThread {
                        daemon.forceStopRunningDaemon()
                        daemon.ensureRunning()
                        ShandeProjectBus.getInstance(project).notifyRefresh()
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
