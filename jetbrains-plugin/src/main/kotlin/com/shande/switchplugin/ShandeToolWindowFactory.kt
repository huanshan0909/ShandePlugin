package com.shande.switchplugin

import com.intellij.icons.AllIcons
import com.intellij.ide.BrowserUtil
import com.intellij.openapi.actionSystem.ActionUpdateThread
import com.intellij.openapi.actionSystem.AnAction
import com.intellij.openapi.actionSystem.AnActionEvent
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.project.DumbAware
import com.intellij.openapi.project.Project
import com.intellij.openapi.util.Disposer
import com.intellij.openapi.wm.ToolWindow
import com.intellij.openapi.wm.ToolWindowFactory
import com.intellij.ui.JBColor
import com.intellij.ui.content.ContentFactory
import com.intellij.ui.jcef.JBCefApp
import com.intellij.ui.jcef.JBCefBrowser
import org.cef.browser.CefBrowser
import org.cef.browser.CefFrame
import org.cef.handler.CefLifeSpanHandlerAdapter
import org.cef.handler.CefLoadHandlerAdapter
import java.awt.BorderLayout
import java.awt.Color
import javax.swing.Box
import javax.swing.BoxLayout
import javax.swing.JButton
import javax.swing.JLabel
import javax.swing.JPanel
import javax.swing.border.EmptyBorder

class ShandeToolWindowFactory : ToolWindowFactory, DumbAware {
    override fun createToolWindowContent(project: Project, toolWindow: ToolWindow) {
        val daemon = DaemonService.getInstance()
        val theme = "light"
        val bgColor = Color(0xf8, 0xfa, 0xfc)

        fun buildUrl(): String {
            val slug = ShandeProjectSettings.getInstance(project).state.profileSlug.ifBlank { "default" }
            return "${daemon.baseUrl()}/?mode=sidebar&embed=1&theme=$theme&lang=${I18n.currentLang()}&profile=$slug&v=${DaemonService.EXPECTED_CORE_VERSION}&_r=${System.currentTimeMillis()}"
        }

        val root = JPanel(BorderLayout()).apply {
            background = bgColor
            isOpaque = true
        }

        var browserRef: JBCefBrowser? = null

        val reloadDashboard = {
            ApplicationManager.getApplication().executeOnPooledThread {
                val ok = daemon.ensureRunning()
                if (ok) {
                    val url = buildUrl()
                    ApplicationManager.getApplication().invokeLater {
                        val b = browserRef
                        if (!project.isDisposed && b != null && !b.isDisposed) {
                            b.loadURL(url)
                        }
                    }
                }
            }
        }

        val bus = ShandeProjectBus.getInstance(project)
        val busListener: () -> Unit = { reloadDashboard() }
        bus.addListener(busListener)
        Disposer.register(toolWindow.disposable) { bus.removeListener(busListener) }

        // Clean native JetBrains New UI title bar actions (zero clunky Swing buttons!)
        val reloadAction = object : AnAction(
            I18n.tr("刷新面板", "Reload Dashboard"),
            I18n.tr("重新加载 Shande Switch 控制台", "Reload Shande Switch dashboard"),
            AllIcons.Actions.Refresh
        ), DumbAware {
            override fun getActionUpdateThread(): ActionUpdateThread = ActionUpdateThread.BGT
            override fun actionPerformed(e: AnActionEvent) {
                reloadDashboard()
            }
        }

        val switchProfileAction = object : AnAction(
            I18n.tr("切换项目 Profile", "Switch Project Profile"),
            I18n.tr("切换当前项目的 API 路由 Profile", "Switch routing profile for this project"),
            AllIcons.Actions.SwapPanels
        ), DumbAware {
            override fun getActionUpdateThread(): ActionUpdateThread = ActionUpdateThread.BGT
            override fun actionPerformed(e: AnActionEvent) {
                SwitchProfileAction.showProfilePicker(project) {
                    reloadDashboard()
                }
            }
        }

        val toggleLangAction = object : AnAction(
            I18n.tr("切换语言 (中/EN)", "Switch Language (中/EN)"),
            I18n.tr("在中文和英文界面间切换", "Toggle Chinese / English UI"),
            AllIcons.General.Web
        ), DumbAware {
            override fun getActionUpdateThread(): ActionUpdateThread = ActionUpdateThread.BGT
            override fun actionPerformed(e: AnActionEvent) {
                val st = ShandeAppSettings.getInstance().state
                val next = if (st.language == "zh") "en" else "zh"
                st.language = next
                ApplicationManager.getApplication().executeOnPooledThread {
                    daemon.updateLanguage(next)
                    ApplicationManager.getApplication().invokeLater {
                        val b = browserRef
                        if (!project.isDisposed && b != null && !b.isDisposed) {
                            b.loadURL(buildUrl())
                        }
                    }
                }
            }
        }

        val openBrowserAction = object : AnAction(
            I18n.tr("在浏览器全屏打开", "Open Full Screen in Browser"),
            I18n.tr("在系统浏览器打开完整版 Token DevTools", "Open full-screen Token DevTools in system browser"),
            AllIcons.Ide.External_link_arrow
        ), DumbAware {
            override fun getActionUpdateThread(): ActionUpdateThread = ActionUpdateThread.BGT
            override fun actionPerformed(e: AnActionEvent) {
                ApplicationManager.getApplication().executeOnPooledThread {
                    daemon.ensureRunning()
                    BrowserUtil.browse("${daemon.baseUrl()}/?lang=${I18n.currentLang()}")
                }
            }
        }

        toolWindow.setTitleActions(listOf(reloadAction, switchProfileAction, toggleLangAction, openBrowserAction))

        if (JBCefApp.isSupported()) {
            // Ensure daemon is up quickly before/as JCEF creates the browser
            ApplicationManager.getApplication().executeOnPooledThread {
                daemon.ensureRunning()
            }

            val browser = JBCefBrowser(buildUrl())
            browserRef = browser
            Disposer.register(toolWindow.disposable, browser)

            browser.component.background = bgColor
            root.add(browser.component, BorderLayout.CENTER)

            // Intercept window.open(...) inside JCEF and open cleanly in user's system browser
            browser.jbCefClient.addLifeSpanHandler(object : CefLifeSpanHandlerAdapter() {
                override fun onBeforePopup(
                    cefBrowser: CefBrowser?,
                    frame: CefFrame?,
                    targetUrl: String?,
                    targetFrameName: String?
                ): Boolean {
                    if (!targetUrl.isNullOrBlank()) {
                        BrowserUtil.browse(targetUrl)
                    }
                    return true
                }
            }, browser.cefBrowser)

            // Auto-retry load if daemon was still starting when JCEF first requested the URL
            var retries = 0
            browser.jbCefClient.addLoadHandler(object : CefLoadHandlerAdapter() {
                override fun onLoadError(
                    cefBrowser: CefBrowser?,
                    frame: CefFrame?,
                    errorCode: org.cef.handler.CefLoadHandler.ErrorCode?,
                    errorText: String?,
                    failedUrl: String?
                ) {
                    if (frame != null && frame.isMain && retries < 6) {
                        retries++
                        ApplicationManager.getApplication().executeOnPooledThread {
                            Thread.sleep(600)
                            daemon.ensureRunning()
                            ApplicationManager.getApplication().invokeLater {
                                if (!project.isDisposed && !browser.isDisposed) {
                                    browser.loadURL(buildUrl())
                                }
                            }
                        }
                    }
                }
            }, browser.cefBrowser)

            // Secondary nudge after daemon confirms healthy (also refreshes if daemon was just upgraded)
            ApplicationManager.getApplication().executeOnPooledThread {
                val (_, beforeVer, _) = daemon.checkHealth()
                if (daemon.ensureRunning()) {
                    val (_, afterVer, _) = daemon.checkHealth()
                    val upgraded = beforeVer != afterVer
                    Thread.sleep(250)
                    ApplicationManager.getApplication().invokeLater {
                        if (!project.isDisposed && !browser.isDisposed &&
                            (upgraded || browser.cefBrowser.url.isNullOrBlank() || browser.cefBrowser.url == "about:blank")
                        ) {
                            browser.loadURL(buildUrl())
                        }
                    }
                }
            }
        } else {
            val fallback = JPanel().apply {
                layout = BoxLayout(this, BoxLayout.Y_AXIS)
                border = EmptyBorder(28, 24, 28, 24)
                background = bgColor
                add(JLabel(I18n.tr("Shande Switch — 多 API 路由与 Token 透视", "Shande Switch — Multi-API Router & Token DevTools")))
                add(Box.createVerticalStrut(8))
                add(JLabel(I18n.tr("当前运行环境不支持内置浏览器 (JCEF)，可直接在系统浏览器打开完整控制台。", "Embedded browser (JCEF) is unavailable in this runtime.")))
                add(Box.createVerticalStrut(14))
                val openBtn = JButton(I18n.tr("在浏览器全屏打开", "Open Full-Screen DevTools in Browser")).apply {
                    addActionListener {
                        ApplicationManager.getApplication().executeOnPooledThread {
                            daemon.ensureRunning()
                            BrowserUtil.browse("${daemon.baseUrl()}/?lang=${I18n.currentLang()}")
                        }
                    }
                }
                add(openBtn)
            }
            root.add(fallback, BorderLayout.CENTER)
        }

        val content = ContentFactory.getInstance().createContent(root, "", false)
        toolWindow.contentManager.addContent(content)
    }
}
