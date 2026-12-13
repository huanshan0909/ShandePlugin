package com.shande.switchplugin

import com.google.gson.JsonParser
import com.intellij.ide.plugins.PluginManagerCore
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.components.Service
import com.intellij.openapi.diagnostic.Logger
import com.intellij.openapi.extensions.PluginId
import java.io.File
import java.net.URI
import java.net.http.HttpClient
import java.net.http.HttpRequest
import java.net.http.HttpResponse
import java.time.Duration

data class DaemonStatusSummary(
    val online: Boolean,
    val version: String = "",
    val activeProfile: String = "default",
    val providerCount: Int = 0,
    val todayRequests: Long = 0,
    val todayTokens: Long = 0,
    val todayCostUsd: Double = 0.0,
    val cacheHitRate: Double = 0.0
)

data class ProfileItem(
    val slug: String,
    val name: String,
    val description: String = ""
)

@Service(Service.Level.APP)
class DaemonService {
    private val log = Logger.getInstance(DaemonService::class.java)
    private val httpClient: HttpClient = HttpClient.newBuilder()
        .connectTimeout(Duration.ofSeconds(2))
        .build()

    fun baseUrl(): String = ShandeAppSettings.getInstance().baseUrl

    fun checkHealth(): Pair<Boolean, String> {
        return try {
            val req = HttpRequest.newBuilder(URI.create("${baseUrl()}/healthz"))
                .timeout(Duration.ofMillis(1200))
                .GET()
                .build()
            val resp = httpClient.send(req, HttpResponse.BodyHandlers.ofString())
            if (resp.statusCode() == 200) {
                val ver = runCatching {
                    JsonParser.parseString(resp.body()).asJsonObject.get("version")?.asString ?: ""
                }.getOrDefault("")
                Pair(true, ver)
            } else {
                Pair(false, "")
            }
        } catch (_: Exception) {
            Pair(false, "")
        }
    }

    fun isHealthy(): Boolean = checkHealth().first

    fun requestShutdown() {
        try {
            val req = HttpRequest.newBuilder(URI.create("${baseUrl()}/api/v1/shutdown"))
                .timeout(Duration.ofMillis(1500))
                .POST(HttpRequest.BodyPublishers.noBody())
                .build()
            httpClient.send(req, HttpResponse.BodyHandlers.discarding())
        } catch (_: Exception) {
            // ignore
        }
    }

    fun ensureRunning(): Boolean {
        val (healthy, ver) = checkHealth()
        val bin = resolveBinary()
        if (healthy) {
            if (bin != null && ver.isNotBlank() && ver != EXPECTED_CORE_VERSION) {
                log.info("Shande Switch: upgrading shande-core v$ver -> v$EXPECTED_CORE_VERSION")
                requestShutdown()
                repeat(12) {
                    Thread.sleep(150)
                    if (!isHealthy()) return@repeat
                }
            } else {
                return true
            }
        }
        if (bin == null) {
            log.warn("Shande Switch: shande-core binary not found")
            return false
        }
        val st = ShandeAppSettings.getInstance().state
        return try {
            if (!System.getProperty("os.name").lowercase().contains("win") && !bin.canExecute()) {
                bin.setExecutable(true)
            }
            ProcessBuilder(bin.absolutePath, "-host", st.host, "-port", st.port.toString())
                .redirectOutput(ProcessBuilder.Redirect.DISCARD)
                .redirectError(ProcessBuilder.Redirect.DISCARD)
                .start()
            repeat(25) {
                Thread.sleep(200)
                if (isHealthy()) return true
            }
            false
        } catch (e: Exception) {
            log.warn("Shande Switch: failed to launch shande-core", e)
            false
        }
    }

    fun resolveBinary(): File? {
        val st = ShandeAppSettings.getInstance().state
        if (st.customBinaryPath.isNotBlank()) {
            val f = File(st.customBinaryPath)
            if (f.exists()) return f
        }

        val osName = System.getProperty("os.name").lowercase()
        val archRaw = System.getProperty("os.arch").lowercase()
        val isWin = osName.contains("win")
        val plat = when {
            isWin -> "win32"
            osName.contains("mac") -> "darwin"
            else -> "linux"
        }
        val arch = if (archRaw.contains("aarch64") || archRaw.contains("arm64")) "arm64" else "x64"
        val binName = if (isWin) "shande-core.exe" else "shande-core"

        val candidates = mutableListOf<File>()
        PluginManagerCore.getPlugin(PluginId.getId("com.shande.switch"))?.pluginPath?.toFile()?.let { root ->
            candidates.add(File(root, "bin/$plat-$arch/$binName"))
            candidates.add(File(root, "bin/$binName"))
        }
        val home = System.getProperty("user.home")
        candidates.add(File(home, ".shande-switch/bin/$binName"))

        return candidates.firstOrNull { it.exists() }
    }

    fun fetchStatus(): DaemonStatusSummary {
        return try {
            val req = HttpRequest.newBuilder(URI.create("${baseUrl()}/api/v1/status"))
                .timeout(Duration.ofSeconds(2))
                .GET()
                .build()
            val resp = httpClient.send(req, HttpResponse.BodyHandlers.ofString())
            if (resp.statusCode() != 200) return DaemonStatusSummary(false)
            val obj = JsonParser.parseString(resp.body()).asJsonObject
            val today = obj.get("today")?.takeIf { it.isJsonObject }?.asJsonObject
            DaemonStatusSummary(
                online = true,
                version = obj.get("version")?.asString ?: "",
                activeProfile = obj.get("active_profile")?.asString ?: "default",
                providerCount = obj.get("provider_count")?.asInt ?: 0,
                todayRequests = today?.get("total_requests")?.asLong ?: 0L,
                todayTokens = today?.get("total_tokens")?.asLong ?: 0L,
                todayCostUsd = today?.get("total_cost_usd")?.asDouble ?: 0.0,
                cacheHitRate = today?.get("cache_hit_rate")?.asDouble ?: 0.0
            )
        } catch (_: Exception) {
            DaemonStatusSummary(false)
        }
    }

    fun fetchProfiles(): List<ProfileItem> {
        return try {
            val req = HttpRequest.newBuilder(URI.create("${baseUrl()}/api/v1/profiles"))
                .timeout(Duration.ofSeconds(2))
                .GET()
                .build()
            val resp = httpClient.send(req, HttpResponse.BodyHandlers.ofString())
            if (resp.statusCode() != 200) return emptyList()
            val obj = JsonParser.parseString(resp.body()).asJsonObject
            val arr = obj.getAsJsonArray("profiles") ?: return emptyList()
            arr.mapNotNull { el ->
                if (!el.isJsonObject) return@mapNotNull null
                val p = el.asJsonObject
                ProfileItem(
                    slug = p.get("slug")?.asString ?: return@mapNotNull null,
                    name = p.get("name")?.asString ?: p.get("slug").asString,
                    description = p.get("description")?.asString ?: ""
                )
            }
        } catch (_: Exception) {
            emptyList()
        }
    }

    fun updateLanguage(lang: String) {
        try {
            val req = HttpRequest.newBuilder(URI.create("${baseUrl()}/api/v1/config"))
                .timeout(Duration.ofSeconds(2))
                .header("Content-Type", "application/json")
                .method("PATCH", HttpRequest.BodyPublishers.ofString("""{"language":"$lang"}"""))
                .build()
            httpClient.send(req, HttpResponse.BodyHandlers.discarding())
        } catch (_: Exception) {
            // ignore
        }
    }

    companion object {
        const val EXPECTED_CORE_VERSION = "0.2.1"

        fun getInstance(): DaemonService =
            ApplicationManager.getApplication().getService(DaemonService::class.java)

        fun fmtTokens(n: Long): String = when {
            n >= 1_000_000L -> String.format("%.1fM", n / 1_000_000.0)
            n >= 1_000L -> String.format("%.1fK", n / 1_000.0)
            else -> n.toString()
        }

        fun fmtCost(usd: Double): String =
            if (usd > 0 && usd < 0.01) String.format("$%.4f", usd) else String.format("$%.2f", usd)
    }
}
