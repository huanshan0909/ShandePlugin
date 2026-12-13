package com.shande.switchplugin

import com.intellij.ide.BrowserUtil
import com.intellij.openapi.actionSystem.ActionUpdateThread
import com.intellij.openapi.actionSystem.AnAction
import com.intellij.openapi.actionSystem.AnActionEvent
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.project.Project
import com.intellij.openapi.ui.Messages
import com.intellij.openapi.ui.popup.JBPopupFactory
import com.intellij.openapi.ui.popup.PopupStep
import com.intellij.openapi.ui.popup.util.BaseListPopupStep

class OpenBrowserAction : AnAction() {
    override fun getActionUpdateThread(): ActionUpdateThread = ActionUpdateThread.BGT

    override fun actionPerformed(e: AnActionEvent) {
        val daemon = DaemonService.getInstance()
        ApplicationManager.getApplication().executeOnPooledThread {
            daemon.ensureRunning()
            BrowserUtil.browse("${daemon.baseUrl()}/?lang=${I18n.currentLang()}")
        }
    }
}

class SwitchProfileAction : AnAction() {
    override fun getActionUpdateThread(): ActionUpdateThread = ActionUpdateThread.BGT

    override fun actionPerformed(e: AnActionEvent) {
        val project = e.project ?: return
        showProfilePicker(project) {}
    }

    companion object {
        fun showProfilePicker(project: Project, onSelected: (String) -> Unit) {
            val daemon = DaemonService.getInstance()
            ApplicationManager.getApplication().executeOnPooledThread {
                daemon.ensureRunning()
                val profiles = daemon.fetchProfiles()
                ApplicationManager.getApplication().invokeLater {
                    if (profiles.isEmpty()) {
                        Messages.showWarningDialog(
                            project,
                            I18n.tr(
                                "无法从 shande-core 获取 Profile 列表（${daemon.baseUrl()}）。",
                                "Could not fetch profiles from shande-core (${daemon.baseUrl()})."
                            ),
                            "Shande Switch"
                        )
                        return@invokeLater
                    }
                    val popup = JBPopupFactory.getInstance().createListPopup(
                        object : BaseListPopupStep<ProfileItem>(
                            I18n.tr("选择当前项目的 Shande Switch Profile", "Select Shande Switch Profile"),
                            profiles
                        ) {
                            override fun getTextFor(value: ProfileItem): String = "${value.name} (/${value.slug})"
                            override fun onChosen(selectedValue: ProfileItem?, finalChoice: Boolean): PopupStep<*>? {
                                if (selectedValue != null) {
                                    ShandeProjectSettings.getInstance(project).state.profileSlug = selectedValue.slug
                                    ShandeProjectBus.getInstance(project).notifyRefresh()
                                    onSelected(selectedValue.slug)
                                }
                                return FINAL_CHOICE
                            }
                        }
                    )
                    popup.showCenteredInCurrentWindow(project)
                }
            }
        }
    }
}
