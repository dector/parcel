package space.dector.parcel.ui.main

import android.app.Application
import android.content.pm.PackageManager
import android.net.Uri
import android.os.SystemClock
import android.provider.DocumentsContract
import androidx.core.content.pm.PackageInfoCompat
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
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
    if (!state.value.signedIn || state.value.busy || state.value.app != null) return
    launchRequest { showCatalog() }
  }

  fun openApp(app: CatalogApp) {
    if (!state.value.signedIn || state.value.busy || state.value.downloading) return
    state.update { it.copy(app = app, builds = emptyList(), nextPath = null, build = null, details = null) }
    launchRequest {
      val page = repository.builds(app)
      state.update { it.copy(builds = page.builds.distinctBy(CatalogBuild::path), nextPath = page.nextPath) }
    }
  }

  fun loadOlder() {
    val current = state.value
    val app = current.app ?: return
    val next = current.nextPath ?: return
    if (current.busy || current.build != null) return
    launchRequest {
      val page = repository.builds(app, next)
      state.update {
        it.copy(builds = (it.builds + page.builds).distinctBy(CatalogBuild::path), nextPath = page.nextPath)
      }
    }
  }

  fun openBuild(build: CatalogBuild) {
    val current = state.value
    if (current.app == null || current.busy || current.downloading) return
    state.update {
      it.copy(build = build, details = null, newerThanInstalled = false, downloadSaved = false)
    }
    launchRequest {
      val details = repository.details(build)
      val newer = withContext(Dispatchers.IO) { isNewerThanInstalled(details) }
      state.update { it.copy(details = details, newerThanInstalled = newer) }
    }
  }

  fun back() {
    val current = state.value
    if (current.downloading || current.app == null) return
    operation?.cancel()
    state.update {
      if (current.build != null) {
        it.copy(build = null, details = null, newerThanInstalled = false, downloadSaved = false, busy = false, error = null)
      } else {
        it.copy(app = null, builds = emptyList(), nextPath = null, busy = false, error = null)
      }
    }
  }

  fun saveApk(uri: Uri) {
    val current = state.value
    val details = current.details ?: return
    if (current.busy || current.downloading) return
    state.update { it.copy(downloading = true, downloadedBytes = 0, downloadTotal = null, downloadSaved = false, error = null) }
    operation = viewModelScope.launch {
      var complete = false
      try {
        withContext(Dispatchers.IO) {
          val stream = resolver.openOutputStream(uri, "wt") ?: throw IOException("No output stream")
          stream.use { output ->
            var lastUpdate = 0L
            repository.download(details, output) { bytes, total ->
              val now = SystemClock.elapsedRealtime()
              if (bytes == 0L || bytes == total || now - lastUpdate >= 150) {
                state.update { it.copy(downloadedBytes = bytes, downloadTotal = total) }
                lastUpdate = now
              }
            }
          }
          complete = true
        }
        state.update { it.copy(downloadSaved = true) }
      } catch (error: CancellationException) {
        throw error
      } catch (error: SessionExpiredException) {
        showExpiredSession()
      } catch (error: ParcelException) {
        state.update { it.copy(error = error.message) }
      } catch (_: IOException) {
        showSaveError()
      } catch (_: SecurityException) {
        showSaveError()
      } catch (_: IllegalArgumentException) {
        showSaveError()
      } finally {
        if (!complete) {
          withContext(NonCancellable + Dispatchers.IO) {
            runCatching { DocumentsContract.deleteDocument(resolver, uri) }
          }
        }
        state.update { it.copy(downloading = false) }
      }
    }
  }

  private fun launchRequest(request: suspend () -> Unit) {
    state.update { it.copy(busy = true, error = null) }
    operation = viewModelScope.launch {
      try {
        request()
        state.update { it.copy(busy = false) }
      } catch (error: CancellationException) {
        throw error
      } catch (_: SessionExpiredException) {
        showExpiredSession()
      } catch (error: IOException) {
        state.update { it.copy(busy = false, error = (error as? ParcelException)?.message ?: "Could not reach Parcel. Try again.") }
      }
    }
  }

  private suspend fun showCatalog() {
    state.update { it.copy(signedIn = true) }
    val apps = repository.catalog()
    state.update { it.copy(apps = apps.distinctBy(CatalogApp::path)) }
  }

  private fun showExpiredSession() {
    state.value = MainScreenUiState(error = "Your session has expired. Sign in again.")
  }

  private fun showSaveError() {
    state.update { it.copy(error = "Could not save the APK to that location. Try again.") }
  }

  @Suppress("DEPRECATION") // PackageInfoFlags overload requires API 33.
  private fun isNewerThanInstalled(details: BuildDetails): Boolean {
    val available = details.versionCode ?: return false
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
  val error: String? = null,
  val apps: List<CatalogApp> = emptyList(),
  val app: CatalogApp? = null,
  val builds: List<CatalogBuild> = emptyList(),
  val nextPath: String? = null,
  val build: CatalogBuild? = null,
  val details: BuildDetails? = null,
  val newerThanInstalled: Boolean = false,
  val downloading: Boolean = false,
  val downloadedBytes: Long = 0,
  val downloadTotal: Long? = null,
  val downloadSaved: Boolean = false,
)
