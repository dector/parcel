package space.dector.parcel.data

import android.content.Context
import java.io.IOException
import java.io.OutputStream
import java.net.URI
import java.net.URLEncoder
import javax.net.ssl.HttpsURLConnection
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.jsoup.nodes.Document

class DataRepository(context: Context, serverUrl: String) {
  private val origin = ParcelOrigin.parse(serverUrl)
  private val sessions = origin?.let { BrowserSessionStore.forOrigin(context, it.value) }
  private val http = origin?.let(::ParcelHttp)

  val isConfigured: Boolean get() = origin != null
  val hasSession: Boolean get() = sessions?.current() != null

  suspend fun signIn(username: String, password: String): Unit = onIo {
    val origin = requireOrigin()
    val sessions = checkNotNull(sessions)
    sessions.changes.withLock {
      val form = "username=${encode(username)}&password=${encode(password)}&next=%2F"
        .toByteArray(Charsets.UTF_8)
      try {
        transport().request(origin.resolve("/login"), form = form) { response, checkActive ->
          when (val status = response.responseCode) {
            303 -> {
              if (origin.redirect(response)?.let { it.rawPath == "/" && it.rawQuery == null } != true) {
                throw ParcelException("The server returned an unexpected sign-in redirect.")
              }
              val session = response.browserSession()?.takeUnless { it.isExpired() }
                ?: throw ParcelException("The server did not start a browser session.")
              checkActive()
              sessions.replace(session)
            }
            401 -> throw ParcelException("Incorrect username or password.")
            429 -> throw ParcelException("Too many sign-in attempts. Try again shortly.")
            else -> throw statusError(status)
          }
        }
      } finally {
        form.fill(0)
      }
    }
  }

  suspend fun signOut(): Unit = onIo {
    val sessions = sessions ?: return@onIo
    val origin = requireOrigin()
    sessions.changes.withLock {
      val session = sessions.current()
      sessions.replace(null)
      if (session != null) {
        try {
          val pageUrl = origin.resolve("/sessions")
          val action = transport().request(pageUrl, session) { response, checkActive ->
            validateGet(response, session, refresh = false)
            val page = response.html(checkActive)
            val current = page.select("section[aria-label='Active sessions'] li").singleOrNull { row ->
              row.select("strong").any { it.text() == "This browser" }
            } ?: unexpectedPage()
            val form = current.select("form[method=post][action]").singleOrNull() ?: unexpectedPage()
            origin.resolve(form.attr("action"), pageUrl).also {
              if (!revokeRoute.matches(it.rawPath) || it.rawQuery != null) unexpectedPage()
            }
          }
          transport().request(action, session, form = byteArrayOf()) { response, _ ->
            when (val status = response.responseCode) {
              401 -> Unit // Already expired.
              303 -> if (!isLoginRedirect(response)) unexpectedPage() else Unit
              else -> throw statusError(status)
            }
          }
        } catch (_: SessionExpiredException) {
          // All that's left is the local session, which is already cleared.
        } catch (_: ParcelException) {
          throw ParcelException("Signed out on this device, but could not revoke the server session.")
        }
      }
    }
  }

  suspend fun catalog(): List<CatalogApp> = onIo {
    val origin = requireOrigin()
    val url = origin.resolve("/")
    val page = getPage(url)
    val list = page.selectFirst("main#catalog ul.app-list") ?: unexpectedPage()
    list.select("a.stored-app").map { row ->
      val appUrl = origin.resolve(row.attr("href"), url).requireRoute(appRoute)
      CatalogApp(row.selectFirst(".app-name")?.text()?.takeIf(String::isNotBlank) ?: unexpectedPage(), appUrl.rawPath)
    }
  }

  suspend fun builds(app: CatalogApp, nextPath: String? = null): BuildPage = onIo {
    val origin = requireOrigin()
    val appUrl = origin.resolve(app.path).requireRoute(appRoute)
    val url = nextPath?.let { paginationUrl(origin.resolve(it, appUrl), appUrl) } ?: appUrl
    val page = getPage(url)
    val uploads = page.selectFirst("main.application-page section[aria-labelledby=uploads-heading]")
      ?: unexpectedPage()
    val builds = uploads.select("ul.application-uploads a.application-upload-details").map { link ->
      val buildUrl = origin.resolve(link.attr("href"), url).requireRoute(buildRoute)
      if (buildUrl.rawPath.substringBeforeLast("/uploads/") != appUrl.rawPath) unexpectedPage()
      val filename = link.selectFirst("strong")?.text()?.takeIf(String::isNotBlank) ?: unexpectedPage()
      val hint = link.selectFirst(".application-hint") ?: unexpectedPage()
      val uploadedAt = hint.selectFirst("time[datetime]")?.attr("datetime")?.takeIf(String::isNotBlank)
        ?: unexpectedPage()
      val version = hint.ownText().trim().removeSuffix("·").trimEnd().takeIf(String::isNotBlank)
        ?: unexpectedPage()
      CatalogBuild(filename, version, uploadedAt, buildUrl.rawPath)
    }
    val older = uploads.select("nav.application-upload-pages a[href]").firstOrNull { it.text() == "Older uploads" }
      ?.let {
        val next = paginationUrl(origin.resolve(it.attr("href"), url), appUrl)
        if (next.rawQuery == url.rawQuery) unexpectedPage()
        "${next.rawPath}?${next.rawQuery}"
      }
    BuildPage(builds, older)
  }

  suspend fun details(build: CatalogBuild): BuildDetails = onIo {
    val origin = requireOrigin()
    val url = origin.resolve(build.path).requireRoute(buildRoute)
    val page = getPage(url)
    val section = page.selectFirst("main.application-page section[aria-labelledby=saved-apk-heading]")
      ?: unexpectedPage()
    val fields = section.select("dl.application-apk-details dt")
      .associate { it.text() to it.nextElementSibling()?.takeIf { sibling -> sibling.tagName() == "dd" }?.text() }
    val packageId = fields["Package ID"]?.takeIf(String::isNotBlank) ?: unexpectedPage()
    val version = fields["Version"]?.takeIf(String::isNotBlank) ?: unexpectedPage()
    val code = namedBuildCode.find(version)?.groupValues?.get(1)?.toLongOrNull()
      ?: unnamedBuildCode.matchEntire(version)?.groupValues?.get(1)?.toLongOrNull()
    val link = section.selectFirst("a.application-action[href]") ?: unexpectedPage()
    val downloadUrl = origin.resolve(link.attr("href"), url)
    if (downloadUrl.rawPath != "${url.rawPath}/download" || downloadUrl.rawQuery != null) unexpectedPage()
    BuildDetails(build, packageId, code, downloadUrl.rawPath)
  }

  suspend fun download(details: BuildDetails, output: OutputStream, onProgress: (Long, Long?) -> Unit): Unit = onIo {
    val origin = requireOrigin()
    val buildUrl = origin.resolve(details.build.path).requireRoute(buildRoute)
    val url = origin.resolve(details.downloadPath, buildUrl)
    if (url.rawPath != "${buildUrl.rawPath}/download" || url.rawQuery != null) unexpectedPage()
    val session = requireSession()
    transport().request(url, session, accept = APK_TYPE) { response, checkActive ->
      validateGet(response, session)
      response.copyApk(output, onProgress, checkActive)
    }
  }

  private suspend fun getPage(url: URI): Document {
    val session = requireSession()
    return transport().request(url, session) { response, checkActive ->
      validateGet(response, session)
      response.html(checkActive).also {
        if (it.selectFirst("form[action='/login'] input[name=password]") != null) expired(session)
      }
    }
  }

  private fun validateGet(response: HttpsURLConnection, session: BrowserSession, refresh: Boolean = true) {
    val status = response.responseCode
    if (status == 401 || isLoginRedirect(response)) expired(session)
    if (status != 200) throw statusError(status)
    if (refresh) {
      response.browserSession()?.let { updated ->
        if (updated.isExpired()) expired(session)
        checkNotNull(sessions).refresh(session, updated)
      }
    }
  }

  private fun isLoginRedirect(response: HttpsURLConnection): Boolean =
    response.responseCode in redirectStatuses && requireOrigin().redirect(response)?.rawPath == "/login"

  private fun expired(session: BrowserSession): Nothing {
    try {
      checkNotNull(sessions).invalidate(session)
    } catch (_: ParcelException) {
      // The in-memory cookie was cleared; the server has already rejected this token.
    }
    throw SessionExpiredException()
  }

  private fun requireOrigin() = origin ?: throw ParcelException("Set a valid HTTPS Parcel server URL first.")
  private fun transport() = checkNotNull(http)
  private fun requireSession() = sessions?.current() ?: throw SessionExpiredException()

  private fun paginationUrl(url: URI, app: URI): URI {
    if (url.rawPath != app.rawPath || !beforeQuery.matches(url.rawQuery.orEmpty())) unexpectedPage()
    return url
  }

  private fun URI.requireRoute(route: Regex): URI {
    if (!route.matches(rawPath) || rawQuery != null) unexpectedPage()
    return this
  }

  private suspend fun <T> onIo(block: suspend () -> T): T = withContext(Dispatchers.IO) {
    ensureActive()
    block()
  }

  private companion object {
    val appRoute = Regex("/apps/[A-Za-z0-9_-]+")
    val buildRoute = Regex("/apps/[A-Za-z0-9_-]+/uploads/[A-Za-z0-9_-]+")
    val revokeRoute = Regex("/sessions/[A-Za-z0-9_-]+/revoke")
    val beforeQuery = Regex("before=[A-Za-z0-9_-]+")
    val namedBuildCode = Regex(" \\(([0-9]+)\\)$")
    val unnamedBuildCode = Regex("Build ([0-9]+)")
    val redirectStatuses = setOf(301, 302, 303, 307, 308)
    fun encode(value: String): String = URLEncoder.encode(value, "UTF-8")
  }
}

data class CatalogApp(val name: String, val path: String)
data class CatalogBuild(val filename: String, val version: String, val uploadedAt: String, val path: String)
data class BuildPage(val builds: List<CatalogBuild>, val nextPath: String?)
data class BuildDetails(val build: CatalogBuild, val packageId: String, val versionCode: Long?, val downloadPath: String)

class SessionExpiredException : IOException("Your session has expired. Sign in again.")
class ParcelException(public override val message: String) : IOException(message)
