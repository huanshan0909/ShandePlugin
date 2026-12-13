package com.shande.switchplugin

import java.util.Locale

object I18n {
    fun currentLang(): String {
        val saved = ShandeAppSettings.getInstance().state.language
        if (saved == "zh" || saved == "en") return saved
        return if (Locale.getDefault().language.equals("zh", ignoreCase = true)) "zh" else "en"
    }

    fun isZh(): Boolean = currentLang() == "zh"

    fun tr(zh: String, en: String): String = if (isZh()) zh else en
}
