package space.dector.parcel.data

import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.OutputStream
import java.net.CookieHandler
import java.net.HttpCookie
import java.net.SocketTimeoutException
import java.net.URI
import java.net.URISyntaxException
import java.util.Locale
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLException
import kotlin.coroutines.EmptyCoroutineContext
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.suspendCancellableCoroutine
import org.jsoup.Jsoup
import org.jsoup.nodes.Document

internal class ParcelOrigin private constructor(private val root: URI) {
  val value: String = root.toString()

  fun resolve(reference: String, from: URI = root): URI = resolveOrNull(reference, from)
    ?: throw ParcelException("The server returned an invalid or off-server link.")

  fun redirect(response: HttpsURLConnection): URI? = response.getHeaderField("Location")
    ?.let { resolveOrNull(it, response.url.toURI()) }

  private fun resolveOrNull(reference: String, from: URI): URI? {
    if (reference.isBlank()) return null
    val ref = parseUri(reference) ?: return null
    val target = if (reference.startsWith('?')) {
      parseUri(from.toString().substringBefore('?') + reference) ?: return null
    } else {
      from.resolve(ref)
    }
    if (!target.scheme.equals("https", ignoreCase = true) || target.rawUserInfo != null ||
      !target.host.equals(root.host, ignoreCase = true) || target.httpsPort() != root.httpsPort() ||
      target.rawFragment != null || target.rawPath.orEmpty().startsWith("//")
    ) return null
    // Reconstruct from the approved origin, never from a link's authority.
    val path = target.rawPath.orEmpty().ifEmpty { "/" }
    return parseUri(value + path + (target.rawQuery?.let { "?$it" } ?: ""))
  }

  companion object {
    fun parse(input: String): ParcelOrigin? {
      val uri = parseUri(input.trim()) ?: return null
      val host = uri.host ?: return null
      val port = uri.httpsPort()
      if (!uri.scheme.equals("https", ignoreCase = true) || uri.rawUserInfo != null ||
        uri.rawQuery != null || uri.rawFragment != null || uri.rawPath !in listOf("", "/") ||
        port !in 1..65535
      ) return null
      return ParcelOrigin(URI("https", null, host.lowercase(Locale.ROOT), if (port == 443) -1 else port, null, null, null))
    }
  }
}

private fun parseUri(value: String): URI? = try {
  URI(value)
} catch (_: URISyntaxException) {
  null
}

private fun URI.httpsPort(): Int = if (port == -1) 443 else port

internal class ParcelHttp(private val origin: ParcelOrigin) {
  // Executed on Dispatchers.IO by the repository. Disconnecting on cancellation is best effort;
  // finite connect/read timeouts and checks between reads/writes also bound non-cooperative I/O.
  suspend fun <T> request(
    url: URI,
    session: BrowserSession? = null,
    form: ByteArray? = null,
    accept: String = "text/html",
    consume: (HttpsURLConnection, () -> Unit) -> T,
  ): T = suspendCancellableCoroutine { continuation ->
    val checkActive: () -> Unit = { continuation.context.ensureActive() }
    try {
      checkActive()
      // Android's URL handler implicitly uses the VM-wide CookieHandler when present. There is
      // no per-connection opt-out: fail closed rather than sharing cookies or changing globals.
      if (CookieHandler.getDefault() != null) {
        throw ParcelException("Parcel cannot open a private browser session while global cookies are enabled.")
      }
      val connection = origin.resolve(url.toString()).toURL().openConnection() as HttpsURLConnection
      continuation.invokeOnCancellation {
        Dispatchers.IO.dispatch(EmptyCoroutineContext, Runnable { connection.disconnect() })
      }
      val result = try {
        connection.instanceFollowRedirects = false
        connection.useCaches = false
        connection.connectTimeout = 15_000
        connection.readTimeout = 30_000
        connection.requestMethod = if (form == null) "GET" else "POST"
        connection.setRequestProperty("Accept", accept)
        connection.setRequestProperty("Accept-Encoding", "identity")
        session?.let { connection.setRequestProperty("Cookie", "$SESSION_COOKIE=${it.token}") }
        if (form != null) {
          connection.setRequestProperty("Origin", origin.value)
          connection.setRequestProperty("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
          connection.doOutput = true
          connection.setFixedLengthStreamingMode(form.size)
        }
        checkActive()
        if (form != null) connection.outputStream.use { it.write(form) }
        val value = consume(connection, checkActive)
        checkActive()
        value
      } finally {
        connection.disconnect()
      }
      continuation.resumeWith(Result.success(result))
    } catch (error: Exception) {
      val safeError = when (error) {
        is ParcelException, is SessionExpiredException -> error
        is SSLException -> ParcelException("Could not verify the Parcel server's secure connection. Check its certificate and your device clock.")
        is SocketTimeoutException -> ParcelException("The Parcel server timed out. Try again.")
        is IOException, is SecurityException -> ParcelException("Could not complete the request. Check your connection and try again.")
        else -> error
      }
      continuation.resumeWithException(safeError)
    }
  }
}

internal fun HttpsURLConnection.html(checkActive: () -> Unit): Document {
  if (mediaType() != "text/html" || !identityEncoding()) unexpectedPage()
  val bytes = ByteArrayOutputStream()
  inputStream.use { input ->
    val buffer = ByteArray(16 * 1024)
    while (true) {
      checkActive()
      val count = input.read(buffer)
      if (count < 0) break
      if (bytes.size() + count > 8 * 1024 * 1024) throw ParcelException("The Parcel page is too large.")
      bytes.write(buffer, 0, count)
    }
  }
  checkActive()
  return Jsoup.parse(bytes.toByteArray().inputStream(), "UTF-8", url.toString())
}

internal const val APK_TYPE = "application/vnd.android.package-archive"

internal fun HttpsURLConnection.copyApk(
  output: OutputStream,
  onProgress: (Long, Long?) -> Unit,
  checkActive: () -> Unit,
) {
  if (mediaType() != APK_TYPE || !identityEncoding() || getHeaderField("Content-Range") != null) {
    throw ParcelException("The server did not return a complete APK download.")
  }
  val total = getHeaderField("Content-Length")?.let { length ->
    length.trim().toLongOrNull()?.takeIf { it > 0 }
      ?: throw ParcelException("The server returned an invalid APK size.")
  }
  var transferred = 0L
  inputStream.use { input ->
    val buffer = ByteArray(64 * 1024)
    checkActive()
    onProgress(0, total)
    while (true) {
      checkActive()
      val count = input.read(buffer)
      if (count < 0) break
      checkActive()
      if (total != null && count > total - transferred) {
        throw ParcelException("The download exceeded the APK size reported by the server.")
      }
      output.write(buffer, 0, count)
      transferred += count
      checkActive()
      onProgress(transferred, total)
    }
  }
  if (transferred == 0L || (total != null && transferred != total)) {
    throw ParcelException("The APK download was incomplete. Try again.")
  }
}

private fun HttpsURLConnection.mediaType(): String? =
  contentType?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)

private fun HttpsURLConnection.identityEncoding(): Boolean =
  contentEncoding?.trim()?.equals("identity", ignoreCase = true) ?: true

internal const val SESSION_COOKIE = "parcel_session"
internal val tokenPattern = Regex("[A-Za-z0-9_-]{1,512}")

internal fun HttpsURLConnection.browserSession(): BrowserSession? {
  val cookies = headerFields.entries.filter { it.key?.equals("Set-Cookie", ignoreCase = true) == true }
    .flatMap { it.value }
    .flatMap { header ->
      try {
        HttpCookie.parse(header)
      } catch (_: IllegalArgumentException) {
        emptyList()
      }
    }
    .filter { it.name == SESSION_COOKIE }
  val cookie = cookies.singleOrNull() ?: return null
  if (cookie.domain != null || cookie.path != "/") return null // Host-only and root-scoped, as issued by Parcel.
  // Only ever use this cookie over HTTPS, including when a TLS-terminating proxy strips Secure.
  if (cookie.maxAge == 0L) return BrowserSession(cookie.value, 0L)
  if (!tokenPattern.matches(cookie.value)) return null
  val expiresAt = cookie.maxAge.takeIf { it > 0 }?.let {
    System.currentTimeMillis() + it.coerceAtMost(400L * 24 * 60 * 60) * 1000
  }
  return BrowserSession(cookie.value, expiresAt)
}

internal fun unexpectedPage(): Nothing = throw ParcelException("The server returned an unexpected Parcel page.")

internal fun statusError(status: Int): ParcelException = when (status) {
  403 -> ParcelException("The Parcel server denied this request.")
  404 -> ParcelException("The requested item was not found on the Parcel server.")
  in 300..399 -> ParcelException("The Parcel server returned an unexpected redirect.")
  in 500..599 -> ParcelException("The Parcel server could not complete the request. Try again later.")
  else -> ParcelException("The Parcel server did not accept the request.")
}
