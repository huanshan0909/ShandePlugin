package com.shande.switchplugin

import com.intellij.ide.BrowserUtil
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.project.DumbAware
import com.intellij.openapi.project.Project
import com.intellij.openapi.wm.ToolWindow
import com.intellij.openapi.wm.ToolWindowFactory
import com.intellij.ui.JBColor
import com.intellij.ui.content.ContentFactory
import com.intellij.ui.jcef.JBCefApp
import com.intellij.ui.jcef.JBCefBrowser
import java.awt.BorderLayout
import java.awt.FlowLayout
import javax.swing.BoxLayout
import javax.swing.JButton
import javax.swing.JLabel
import javax.swing.JPanel
import javax.swing.border.EmptyBorder

class ShandeToolWindowFactory : ToolWindowFactory, DumbAware {
    override fun createToolWindowContent(project: Project, toolWindow: ToolWindow) {
        val daemon = DaemonService.getInstance()
        val root = JPanel(BorderLayout())

        // Top compact native toolbar (always available even if JCEF reloads or degrades)
        val toolbar = JPanel(FlowLayout(FlowLayout.LEFT, 6, 4))
        val profileSlug = ShandeProjectSettings.getInstance(project).state.profileSlug
        val profileLabel = JLabel("Profile: $profileSlug")
        val reloadBtn = JButton("Reload")
        val switchBtn = JButton("Switch Profile")
        val browserBtn = JButton("Full Screen (Browser)")

        toolbar.add(profileLabel)
        toolbar.add(reloadBtn)
        toolbar.add(switchBtn)
        toolbar.add(browserBtn)
        root.add(toolbar, BorderLayout.NORTH)

        browserBtn.addActionListener {
            ApplicationManager.getApplication().executeOnPooledThread {
                daemon.ensureRunning()
                BrowserUtil.browse(daemon.baseUrl())
            }
        }

        val theme = if (JBColor.isBright()) "light" else "dark"
        val embedUrl = "${daemon.baseUrl()}/?embed=1&theme=$theme"

        if (JBCefApp.isSupported()) {
            val browser = JBCefBrowser("about:blank")
            root.add(browser.component, BorderLayout.CENTER)

            val loadPage = {
                ApplicationManager.getApplication().executeOnPooledThread {
                    daemon.ensureRunning()
                    browser.loadURL(embedUrl)
                }
            }
            reloadBtn.addActionListener { loadPage() }
            switchBtn.addActionListener {
                SwitchProfileAction.showProfilePicker(project) { newSlug ->
                    profileLabel.text = "Profile: $newSlug"
                    loadPage()
                }
            }
            loadPage()
        } else {
            // Graceful Swing fallback for headless / non-JCEF environments
            val fallback = JPanel().apply {
                layout = BoxLayout(this, BoxLayout.Y_AXIS)
                border = EmptyBorder(24, 20, 24, 20)
                add(JLabel("Shande Switch — Multi-API Router & Token DevTools"))
                add(JLabel("Embedded browser (JCEF) is unavailable in this runtime."))
                add(JLabel("Daemon URL: ${daemon.baseUrl()}"))
                val openBtn = JButton("Open Full-Screen DevTools in Browser").apply {
                    addActionListener {
                        ApplicationManager.getApplication().executeOnPooledThread {
                            daemon.ensureRunning()
                            BrowserUtil.browse(daemon.baseUrl())
                        }
                    }
                }
                add(openBtn)
            }
            root.add(fallback, BorderLayout.CENTER)
            switchBtn.addActionListener {
                SwitchProfileAction.showProfilePicker(project) { newSlug ->
                    profileLabel.text = "Profile: $newSlug"
                }
            }
        }

        val content = ContentFactory.getInstance().createContent(root, "", false)
        toolWindow.contentManager.addContent(content)
    }
}
