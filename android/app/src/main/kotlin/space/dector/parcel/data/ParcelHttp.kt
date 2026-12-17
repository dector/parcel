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
import org.json.JSONException
import org.json.JSONObject
import org.json.JSONTokener

internal class ParcelOrigin private constructor(private val root: URI) {
  val value: String = root.toString()

  fun resolve(path: String): URI {
    val ref = parseUri(path) ?: unexpectedResponse()
    if (!path.startsWith('/') || path.startsWith("//") || ref.rawAuthority != null ||
      ref.isAbsolute || ref.rawFragment != null
    ) unexpectedResponse()
    // Always reconstruct from the approved HTTPS origin, never from a response's authority.
    return parseUri(value + path) ?: unexpectedResponse()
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
    path: String,
    session: BrowserSession? = null,
    method: String = "GET",
    jsonBody: ByteArray? = null,
    accept: String = JSON_TYPE,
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
      val connection = origin.resolve(path).toURL().openConnection() as HttpsURLConnection
      continuation.invokeOnCancellation {
        Dispatchers.IO.dispatch(EmptyCoroutineContext, Runnable { connection.disconnect() })
      }
      val result = try {
        connection.instanceFollowRedirects = false
        connection.useCaches = false
        connection.connectTimeout = 15_000
        connection.readTimeout = 30_000
        connection.requestMethod = method
        connection.setRequestProperty("Accept", accept)
        connection.setRequestProperty("Accept-Encoding", "identity")
        session?.let { connection.setRequestProperty("Cookie", "$SESSION_COOKIE=${it.token}") }
        if (method == "POST" || method == "DELETE") connection.setRequestProperty("Origin", origin.value)
        if (jsonBody != null) {
          connection.setRequestProperty("Content-Type", "$JSON_TYPE; charset=UTF-8")
          connection.doOutput = true
          connection.setFixedLengthStreamingMode(jsonBody.size)
        }
        checkActive()
        if (jsonBody != null) connection.outputStream.use { it.write(jsonBody) }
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
        is JSONException -> ParcelException("The server returned an unexpected Parcel JSON response.")
        is SSLException -> ParcelException("Could not verify the Parcel server's secure connection. Check its certificate and your device clock.")
        is SocketTimeoutException -> ParcelException("The Parcel server timed out. Try again.")
        is IOException, is SecurityException -> ParcelException("Could not complete the request. Check your connection and try again.")
        else -> error
      }
      continuation.resumeWithException(safeError)
    }
  }
}

internal const val JSON_TYPE = "application/json"
private const val MAX_JSON_BYTES = 8 * 1024 * 1024

internal fun HttpsURLConnection.readJson(checkActive: () -> Unit): JSONObject {
  if (mediaType() != JSON_TYPE || !identityEncoding()) unexpectedResponse()
  val bytes = ByteArrayOutputStream()
  inputStream.use { input ->
    val buffer = ByteArray(16 * 1024)
    while (true) {
      checkActive()
      val count = input.read(buffer)
      if (count < 0) break
      if (count > MAX_JSON_BYTES - bytes.size()) throw ParcelException("The Parcel response is too large.")
      bytes.write(buffer, 0, count)
    }
  }
  checkActive()
  val json = JSONTokener(bytes.toString("UTF-8"))
  val value = json.nextValue() as? JSONObject ?: unexpectedResponse()
  if (json.nextClean() != '\u0000') unexpectedResponse()
  return value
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

internal fun unexpectedResponse(): Nothing = throw ParcelException("The server returned an unexpected Parcel response.")

internal fun statusError(status: Int): ParcelException = when (status) {
  403 -> ParcelException("The Parcel server denied this request.")
  404 -> ParcelException("The requested item was not found on the Parcel server.")
  in 300..399 -> ParcelException("The Parcel server returned an unexpected redirect.")
  in 500..599 -> ParcelException("The Parcel server could not complete the request. Try again later.")
  else -> ParcelException("The Parcel server did not accept the request.")
}
