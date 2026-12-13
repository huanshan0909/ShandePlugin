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
    private val lifecycleLock = Any()
    private val httpClient: HttpClient = HttpClient.newBuilder()
        .connectTimeout(Duration.ofSeconds(2))
        .build()

    fun baseUrl(): String = ShandeAppSettings.getInstance().baseUrl

    fun checkHealth(): Triple<Boolean, String, String> {
        return try {
            val req = HttpRequest.newBuilder(URI.create("${baseUrl()}/healthz"))
                .timeout(Duration.ofMillis(1200))
                .GET()
                .build()
            val resp = httpClient.send(req, HttpResponse.BodyHandlers.ofString())
            if (resp.statusCode() == 200) {
                val obj = runCatching { JsonParser.parseString(resp.body()).asJsonObject }.getOrNull()
                val ver = obj?.get("version")?.asString ?: ""
                val svc = obj?.get("service")?.asString ?: ""
                Triple(true, ver, svc)
            } else {
                Triple(false, "", "")
            }
        } catch (_: Exception) {
            Triple(false, "", "")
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

    fun forceStopRunningDaemon() {
        val st = ShandeAppSettings.getInstance().state
        // Step 1: graceful shutdown (shande-core >= 0.2.0)
        requestShutdown()
        repeat(8) {
            Thread.sleep(150)
            if (!isHealthy()) return
        }
        // Step 2: zombie daemon without /api/v1/shutdown (e.g. v0.1.0) — kill PID only if daemon.json matches host & port
        val isWin = System.getProperty("os.name").lowercase().contains("win")
        runCatching {
            val daemonFile = File(System.getProperty("user.home"), ".shande-switch/daemon.json")
            if (daemonFile.exists()) {
                val obj = JsonParser.parseString(daemonFile.readText()).asJsonObject
                val dHost = obj.get("host")?.asString ?: ""
                val dPort = obj.get("port")?.asInt ?: -1
                val pid = obj.get("pid")?.asLong ?: 0L
                if (pid > 0L && (dHost.isBlank() || dHost == st.host) && (dPort < 0 || dPort == st.port)) {
                    if (isWin) {
                        ProcessBuilder("taskkill", "/F", "/PID", pid.toString()).start().waitFor()
                    } else {
                        ProcessBuilder("kill", "-9", pid.toString()).start().waitFor()
                    }
                }
            }
        }
        repeat(8) {
            Thread.sleep(150)
            if (!isHealthy()) return
        }
        // Step 3: final fallback on default port if healthz confirmed it's shande-core holding the port
        val (stillOk, _, stillSvc) = checkHealth()
        if (st.port == 18765 && stillOk && stillSvc == "shande-core") {
            runCatching {
                if (isWin) {
                    ProcessBuilder("taskkill", "/F", "/IM", "shande-core.exe").start().waitFor()
                } else {
                    ProcessBuilder("pkill", "-9", "-x", "shande-core").start().waitFor()
                }
            }
            repeat(10) {
                Thread.sleep(150)
                if (!isHealthy()) return
            }
        }
    }

    fun ensureRunning(): Boolean = synchronized(lifecycleLock) {
        val (healthy, ver, _) = checkHealth()
        val bin = resolveBinary()
        if (healthy) {
            // Upgrade ONLY if running daemon is older than EXPECTED_CORE_VERSION (never downgrade a newer daemon!)
            if (bin != null && compareSemver(ver.ifBlank { "0.0.0" }, EXPECTED_CORE_VERSION) < 0) {
                log.info("Shande Switch: upgrading shande-core v$ver -> v$EXPECTED_CORE_VERSION")
                forceStopRunningDaemon()
            } else {
                return@synchronized true
            }
        }
        if (bin == null) {
            log.warn("Shande Switch: shande-core binary not found")
            return@synchronized false
        }
        val st = ShandeAppSettings.getInstance().state
        try {
            if (!System.getProperty("os.name").lowercase().contains("win") && !bin.canExecute()) {
                bin.setExecutable(true)
            }
            ProcessBuilder(bin.absolutePath, "-host", st.host, "-port", st.port.toString())
                .redirectOutput(ProcessBuilder.Redirect.DISCARD)
                .redirectError(ProcessBuilder.Redirect.DISCARD)
                .start()
            repeat(30) {
                Thread.sleep(200)
                val (ok, v, _) = checkHealth()
                if (ok && compareSemver(v.ifBlank { "0.0.0" }, EXPECTED_CORE_VERSION) >= 0) return@synchronized true
            }
            isHealthy()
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
        const val EXPECTED_CORE_VERSION = "0.2.4"

        fun compareSemver(a: String, b: String): Int {
            val pa = a.removePrefix("v").removePrefix("V").split(".").map { it.toIntOrNull() ?: 0 }
            val pb = b.removePrefix("v").removePrefix("V").split(".").map { it.toIntOrNull() ?: 0 }
            val len = maxOf(pa.size, pb.size, 3)
            for (i in 0 until len) {
                val da = pa.getOrElse(i) { 0 }
                val db = pb.getOrElse(i) { 0 }
                if (da != db) return da - db
            }
            return 0
        }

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
