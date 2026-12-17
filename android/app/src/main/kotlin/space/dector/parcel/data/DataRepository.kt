package space.dector.parcel.data

import android.content.Context
import java.io.IOException
import java.io.OutputStream
import javax.net.ssl.HttpsURLConnection
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONObject

class DataRepository(context: Context, serverUrl: String) {
  private val origin = ParcelOrigin.parse(serverUrl)
  private val sessions = origin?.let { BrowserSessionStore.forOrigin(context, it.value) }
  private val http = origin?.let(::ParcelHttp)

  val isConfigured: Boolean get() = origin != null
  val hasSession: Boolean get() = sessions?.current() != null

  suspend fun signIn(username: String, password: String): Unit = onIo {
    val transport = transport()
    val store = checkNotNull(sessions)
    store.changes.withLock {
      val body = JSONObject().put("username", username).put("password", password)
        .toString().toByteArray(Charsets.UTF_8)
      try {
        if (body.size > 8 * 1024) throw ParcelException("The sign-in request is too large.")
        transport.request(SESSION_PATH, method = "POST", jsonBody = body) { response, checkActive ->
          when (val status = response.responseCode) {
            200 -> {
              if (response.readJson(checkActive).string("username") != username) unexpectedResponse()
              val session = response.browserSession()?.takeUnless { it.isExpired() }
                ?: throw ParcelException("The server did not start a session.")
              checkActive()
              store.replace(session)
            }
            401 -> throw ParcelException("Incorrect username or password.")
            429 -> throw ParcelException("Too many sign-in attempts. Try again shortly.")
            else -> throw statusError(status)
          }
        }
      } finally {
        body.fill(0)
      }
    }
  }

  suspend fun signOut(): Unit = onIo {
    val store = sessions ?: return@onIo
    store.changes.withLock {
      val session = store.current()
      store.replace(null)
      if (session != null) {
        try {
          transport().request(SESSION_PATH, session, method = "DELETE") { response, _ ->
            when (val status = response.responseCode) {
              204, 401 -> Unit // Revoked or already expired.
              else -> throw statusError(status)
            }
          }
        } catch (_: ParcelException) {
          throw ParcelException("Signed out on this device, but could not revoke the server session.")
        }
      }
    }
  }

  suspend fun catalog(): List<CatalogApp> = onIo {
    getJson(APPS_PATH) { json, checkActive ->
      val apps = json.getJSONArray("apps")
      List(apps.length()) { index ->
        checkActive()
        val app = apps.getJSONObject(index)
        CatalogApp(app.string("name"), "$APPS_PATH/${app.string("uid").requireId()}")
      }
    }
  }

  suspend fun builds(app: CatalogApp, before: String? = null): BuildPage = onIo {
    if (!appRoute.matches(app.path)) unexpectedResponse()
    val path = "${app.path}/builds" + (before?.let { "?before=${it.requireId()}" } ?: "")
    getJson(path) { json, checkActive ->
      val cursor = json.nullableString("nextCursor")?.requireId()
      if (cursor != null && cursor == before) unexpectedResponse()
      val builds = json.getJSONArray("builds")
      BuildPage(List(builds.length()) { index ->
        checkActive()
        builds.getJSONObject(index).build(app.path)
      }, cursor)
    }
  }

  suspend fun details(build: CatalogBuild): BuildDetails = onIo {
    if (!buildRoute.matches(build.path)) unexpectedResponse()
    getJson(build.path) { json, _ ->
      val current = json.build(build.path.substringBeforeLast("/builds/"))
      if (current.path != build.path) unexpectedResponse()
      val path = json.nullableString("downloadPath")
      if (path != null && path != "${current.path}/download") unexpectedResponse()
      BuildDetails(current, json.string("packageId"), path.takeIf { current.downloadAvailable })
    }
  }

  suspend fun download(details: BuildDetails, output: OutputStream, onProgress: (Long, Long?) -> Unit): Unit = onIo {
    val path = details.downloadPath?.takeIf { details.build.downloadAvailable }
      ?: throw ParcelException("This build is unavailable for download.")
    if (!buildRoute.matches(details.build.path) || path != "${details.build.path}/download") unexpectedResponse()
    get(path, accept = APK_TYPE) { response, checkActive ->
      response.copyApk(output, onProgress, checkActive)
    }
  }

  private suspend fun <T> getJson(path: String, decode: (JSONObject, () -> Unit) -> T): T =
    get(path) { response, checkActive -> decode(response.readJson(checkActive), checkActive) }

  private suspend fun <T> get(
    path: String,
    accept: String = JSON_TYPE,
    consume: (HttpsURLConnection, () -> Unit) -> T,
  ): T {
    val transport = transport()
    val store = checkNotNull(sessions)
    val session = store.current() ?: throw SessionExpiredException()
    return transport.request(path, session, accept = accept) { response, checkActive ->
      val status = response.responseCode
      checkActive()
      if (status == 401) expired(store, session)
      // The server renews authenticated GETs even when the requested item isn't found.
      if (status !in 300..399) {
        response.browserSession()?.let { updated ->
          if (updated.isExpired()) expired(store, session)
          store.refresh(session, updated)
        }
      }
      if (status != 200) throw statusError(status)
      consume(response, checkActive)
    }
  }

  private fun expired(store: BrowserSessionStore, session: BrowserSession): Nothing {
    try {
      store.invalidate(session)
    } catch (_: ParcelException) {
      // The in-memory cookie was cleared; the server has already rejected this token.
    }
    throw SessionExpiredException()
  }

  private fun transport() = http ?: throw ParcelException("Set a valid HTTPS Parcel server URL first.")

  private suspend fun <T> onIo(block: suspend () -> T): T = withContext(Dispatchers.IO) {
    ensureActive()
    block()
  }

  private companion object {
    const val SESSION_PATH = "/api/v1/session"
    const val APPS_PATH = "/api/v1/catalog/apps"
    const val ID = "[A-Za-z0-9_-]+"
    val id = Regex(ID)
    val appRoute = Regex("$APPS_PATH/$ID")
    val buildRoute = Regex("$APPS_PATH/$ID/builds/$ID")

    fun String.requireId() = takeIf(id::matches) ?: unexpectedResponse()

    fun JSONObject.build(appPath: String) = CatalogBuild(
      filename = string("filename"),
      versionName = string("versionName"),
      versionCode = when (val code = get("versionCode")) {
        is Int -> code.toLong()
        is Long -> code
        else -> unexpectedResponse()
      },
      uploadedAt = string("uploadedAt"),
      path = "$appPath/builds/${string("uid").requireId()}",
      downloadAvailable = get("downloadAvailable") as? Boolean ?: unexpectedResponse(),
    )

    fun JSONObject.string(key: String) = get(key) as? String ?: unexpectedResponse()

    fun JSONObject.nullableString(key: String): String? = when (val value = get(key)) {
      JSONObject.NULL -> null
      is String -> value
      else -> unexpectedResponse()
    }
  }
}

data class CatalogApp(val name: String, val path: String)

data class CatalogBuild(
  val filename: String,
  val versionName: String,
  val versionCode: Long,
  val uploadedAt: String,
  val path: String,
  val downloadAvailable: Boolean,
) {
  val version: String get() = when (versionName.firstOrNull()) {
    null -> "Build $versionCode"
    in '0'..'9' -> "v$versionName ($versionCode)"
    else -> "$versionName ($versionCode)"
  }
}

data class BuildPage(val builds: List<CatalogBuild>, val nextCursor: String?)
data class BuildDetails(val build: CatalogBuild, val packageId: String, val downloadPath: String?)

class SessionExpiredException : IOException("Your session has expired. Sign in again.")
class ParcelException(public override val message: String) : IOException(message)
