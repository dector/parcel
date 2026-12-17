package space.dector.parcel.ui.main

import android.app.Application
import android.content.pm.PackageManager
import android.net.Uri
import android.os.SystemClock
import android.provider.DocumentsContract
import androidx.core.content.pm.PackageInfoCompat
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import java.io.File
import java.io.IOException
import java.io.OutputStream
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import space.dector.parcel.BuildConfig
import space.dector.parcel.data.BuildDetails
import space.dector.parcel.data.CatalogApp
import space.dector.parcel.data.CatalogBuild
import space.dector.parcel.data.DataRepository
import space.dector.parcel.data.ParcelException
import space.dector.parcel.data.SessionExpiredException

class MainScreenViewModel(application: Application) : AndroidViewModel(application) {
  private val repository = DataRepository(application, BuildConfig.PARCEL_SERVER_URL)
  private val resolver = application.contentResolver
  private val packages = application.packageManager
  private val state = MutableStateFlow(MainScreenUiState(configured = repository.isConfigured))
  val uiState = state.asStateFlow()
  private var operation: Job? = null

  init {
    if (repository.isConfigured) {
      launchRequest {
        if (withContext(Dispatchers.IO) { repository.hasSession }) showCatalog()
      }
    }
  }

  fun signIn(username: String, password: String) {
    val current = state.value
    if (!current.configured || current.signedIn || current.busy || username.isBlank() || password.isEmpty()) return
    launchRequest {
      repository.signIn(username, password)
      showCatalog()
    }
  }

  fun signOut() {
    if (!state.value.signedIn || state.value.busy || state.value.downloading) return
    launchRequest {
      state.value = MainScreenUiState(busy = true)
      repository.signOut()
    }
  }

  fun refresh() {
    val current = state.value
    if (!current.signedIn || current.busy || current.downloading || current.installApk != null) return
    launchRequest(refreshing = true) {
      when {
        current.build != null -> showBuildDetails(current.build)
        current.app != null -> showLatestBuilds(current.app)
        else -> showCatalog()
      }
    }
  }

  fun openApp(app: CatalogApp) {
    if (!state.value.signedIn || state.value.busy || state.value.downloading) return
    state.update { it.copy(app = app, builds = emptyList(), nextCursor = null, build = null, details = null) }
    launchRequest { showLatestBuilds(app) }
  }

  fun loadOlder() {
    val current = state.value
    val app = current.app ?: return
    val next = current.nextCursor ?: return
    if (current.busy || current.build != null) return
    launchRequest {
      val page = repository.builds(app, next)
      state.update {
        it.copy(builds = (it.builds + page.builds).distinctBy(CatalogBuild::path), nextCursor = page.nextCursor)
      }
    }
  }

  fun openBuild(build: CatalogBuild) {
    val current = state.value
    if (current.app == null || current.busy || current.downloading) return
    state.update {
      it.copy(build = build, details = null, newerThanInstalled = false, downloadSaved = false)
    }
    launchRequest { showBuildDetails(build) }
  }

  fun back() {
    val current = state.value
    if (current.downloading || current.installApk != null || current.app == null) return
    operation?.cancel()
    state.update {
      if (current.build != null) {
        it.copy(
          build = null, details = null, newerThanInstalled = false, downloadSaved = false,
          busy = false, refreshing = false, error = null,
        )
      } else {
        it.copy(app = null, builds = emptyList(), nextCursor = null, busy = false, refreshing = false, error = null)
      }
    }
  }

  fun saveApk(uri: Uri) = downloadApk { details ->
    var complete = false
    try {
      val stream = resolver.openOutputStream(uri, "wt") ?: throw IOException("No output stream")
      stream.use { output -> transferApk(details, output) }
      complete = true
      null
    } finally {
      if (!complete) {
        try {
          DocumentsContract.deleteDocument(resolver, uri)
        } catch (_: Exception) {
          // Some document providers do not allow deleting a partial download.
        }
      }
    }
  }

  fun prepareInstall() = downloadApk(installing = true) { details ->
    val directory = File(getApplication<Application>().cacheDir, "installer")
    if (!directory.isDirectory && !directory.mkdirs()) throw IOException("Installer cache unavailable")
    // Keep recent APKs available while Android's installer may still be reading them.
    val cutoff = System.currentTimeMillis() - 24 * 60 * 60 * 1000L
    directory.listFiles { file -> file.name.endsWith(".apk") && file.lastModified() < cutoff }
      ?.forEach { it.delete() }
    val file = File.createTempFile("parcel-", ".apk", directory)
    try {
      file.outputStream().use { output -> transferApk(details, output) }
      file
    } catch (error: Exception) {
      file.delete()
      throw error
    }
  }

  fun installerHandled(file: File, error: String? = null) {
    if (state.value.installApk != file) return
    state.update { it.copy(installApk = null, error = error) }
    if (error != null) viewModelScope.launch(Dispatchers.IO) { file.delete() }
  }

  private fun downloadApk(installing: Boolean = false, write: suspend (BuildDetails) -> File?) {
    val current = state.value
    val details = current.details ?: return
    if (details.downloadPath == null || current.busy || current.downloading || current.installApk != null) return
    state.update {
      it.copy(
        downloading = true, installing = installing, downloadedBytes = 0, downloadTotal = null,
        downloadSaved = false, error = null
      )
    }
    operation = viewModelScope.launch {
      try {
        val file = withContext(Dispatchers.IO) { write(details) }
        state.update { it.copy(downloadSaved = !installing, installApk = file) }
      } catch (error: CancellationException) {
        throw error
      } catch (_: SessionExpiredException) {
        showExpiredSession()
      } catch (error: ParcelException) {
        state.update { it.copy(error = error.message) }
      } catch (_: IOException) {
        showDownloadError(installing)
      } catch (_: SecurityException) {
        showDownloadError(installing)
      } catch (_: IllegalArgumentException) {
        showDownloadError(installing)
      } finally {
        state.update { it.copy(downloading = false, installing = false) }
      }
    }
  }

  private suspend fun transferApk(details: BuildDetails, output: OutputStream) {
    var lastUpdate = 0L
    repository.download(details, output) { bytes, total ->
      val now = SystemClock.elapsedRealtime()
      if (bytes == 0L || bytes == total || now - lastUpdate >= 150) {
        state.update { it.copy(downloadedBytes = bytes, downloadTotal = total) }
        lastUpdate = now
      }
    }
  }

  private fun launchRequest(refreshing: Boolean = false, request: suspend () -> Unit) {
    state.update { it.copy(busy = true, refreshing = refreshing, error = null) }
    operation = viewModelScope.launch {
      try {
        request()
        state.update { it.copy(busy = false, refreshing = false) }
      } catch (error: CancellationException) {
        throw error
      } catch (_: SessionExpiredException) {
        showExpiredSession()
      } catch (error: IOException) {
        state.update {
          it.copy(
            busy = false, refreshing = false,
            error = (error as? ParcelException)?.message ?: "Could not reach Parcel. Try again.",
          )
        }
      }
    }
  }

  private suspend fun showCatalog() {
    state.update { it.copy(signedIn = true) }
    val apps = repository.catalog()
    state.update { it.copy(apps = apps.distinctBy(CatalogApp::path)) }
  }

  private suspend fun showLatestBuilds(app: CatalogApp) {
    val page = repository.builds(app)
    state.update { it.copy(builds = page.builds.distinctBy(CatalogBuild::path), nextCursor = page.nextCursor) }
  }

  private suspend fun showBuildDetails(build: CatalogBuild) {
    val details = repository.details(build)
    val newer = withContext(Dispatchers.IO) { isNewerThanInstalled(details) }
    state.update { it.copy(build = details.build, details = details, newerThanInstalled = newer) }
  }

  private fun showExpiredSession() {
    state.value = MainScreenUiState(error = "Your session has expired. Sign in again.")
  }

  private fun showDownloadError(installing: Boolean) {
    val message = if (installing) "Could not prepare the APK for installation. Try again."
    else "Could not save the APK to that location. Try again."
    state.update { it.copy(error = message) }
  }

  @Suppress("DEPRECATION") // PackageInfoFlags overload requires API 33.
  private fun isNewerThanInstalled(details: BuildDetails): Boolean {
    val available = details.build.versionCode
    return try {
      available > PackageInfoCompat.getLongVersionCode(packages.getPackageInfo(details.packageId, 0))
    } catch (_: PackageManager.NameNotFoundException) {
      false
    } catch (_: SecurityException) {
      false
    }
  }
}

data class MainScreenUiState(
  val configured: Boolean = true,
  val signedIn: Boolean = false,
  val busy: Boolean = false,
  val refreshing: Boolean = false,
  val error: String? = null,
  val apps: List<CatalogApp> = emptyList(),
  val app: CatalogApp? = null,
  val builds: List<CatalogBuild> = emptyList(),
  val nextCursor: String? = null,
  val build: CatalogBuild? = null,
  val details: BuildDetails? = null,
  val newerThanInstalled: Boolean = false,
  val downloading: Boolean = false,
  val installing: Boolean = false,
  val installApk: File? = null,
  val downloadedBytes: Long = 0,
  val downloadTotal: Long? = null,
  val downloadSaved: Boolean = false,
)
