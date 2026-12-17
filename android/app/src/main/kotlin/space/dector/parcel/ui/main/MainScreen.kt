package space.dector.parcel.ui.main

import android.content.ActivityNotFoundException
import android.content.Intent
import android.os.Build
import android.provider.Settings
import android.text.format.Formatter
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.TextObfuscationMode
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedSecureTextField
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.pullToRefresh
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.core.content.FileProvider
import androidx.core.net.toUri
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import space.dector.parcel.R
import space.dector.parcel.data.CatalogApp
import space.dector.parcel.data.CatalogBuild

private const val ApkMimeType = "application/vnd.android.package-archive"

@Composable
fun MainScreen(viewModel: MainScreenViewModel) {
  val context = LocalContext.current
  val state by viewModel.uiState.collectAsStateWithLifecycle()
  var pendingBuildPath by rememberSaveable { mutableStateOf<String?>(null) }
  var pendingInstallPath by rememberSaveable { mutableStateOf<String?>(null) }
  val canGoBack = state.configured && state.signedIn && (state.app != null || state.build != null)
  val navigationLocked = state.downloading || state.installApk != null ||
    pendingBuildPath != null || pendingInstallPath != null
  var pickerError by remember(state.build?.path) { mutableStateOf<String?>(null) }

  val saveDocument = rememberLauncherForActivityResult(
    ActivityResultContracts.CreateDocument(ApkMimeType)
  ) { uri ->
    val path = pendingBuildPath
    pendingBuildPath = null
    val current = viewModel.uiState.value
    if (uri != null && path != null && current.configured && current.signedIn &&
      current.build?.path == path && current.details?.downloadPath != null && !current.downloading
    ) {
      viewModel.saveApk(uri)
    }
  }

  val installPermission = rememberLauncherForActivityResult(
    ActivityResultContracts.StartActivityForResult()
  ) {
    val path = pendingInstallPath
    pendingInstallPath = null
    val current = viewModel.uiState.value
    if (path != null && current.signedIn && current.build?.path == path && current.details?.downloadPath != null) {
      if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O || context.packageManager.canRequestPackageInstalls()) {
        viewModel.prepareInstall()
      } else {
        pickerError = "Allow Parcel to install unknown apps in Android settings, or use Save APK."
      }
    }
  }

  LaunchedEffect(state.installApk) {
    val file = state.installApk ?: return@LaunchedEffect
    val error = try {
      val uri = FileProvider.getUriForFile(context, "${context.packageName}.installer", file)
      context.startActivity(Intent(Intent.ACTION_VIEW).apply {
        setDataAndType(uri, ApkMimeType)
        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
      })
      null
    } catch (_: ActivityNotFoundException) {
      "No Android package installer is available. You can still save the APK."
    } catch (_: SecurityException) {
      "Android blocked the installer. Check Parcel’s install permission or save the APK."
    } catch (_: IllegalArgumentException) {
      "Could not open this APK in the installer. Try downloading it again."
    }
    viewModel.installerHandled(file, error)
  }

  BackHandler(enabled = canGoBack) {
    if (!navigationLocked) viewModel.back()
  }

  MainScreenContent(
    state = state,
    navigationLocked = navigationLocked,
    pickerError = pickerError,
    onBack = viewModel::back,
    onRefresh = viewModel::refresh,
    onSignOut = viewModel::signOut,
    onSignIn = viewModel::signIn,
    onOpenApp = viewModel::openApp,
    onOpenBuild = viewModel::openBuild,
    onLoadOlder = viewModel::loadOlder,
    onInstallApk = { build ->
      pickerError = null
      if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O &&
        !context.packageManager.canRequestPackageInstalls()
      ) {
        pendingInstallPath = build.path
        try {
          installPermission.launch(Intent(
            Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
            "package:${context.packageName}".toUri()
          ))
        } catch (_: ActivityNotFoundException) {
          pendingInstallPath = null
          pickerError = "Android install settings are unavailable. You can still save the APK."
        } catch (_: SecurityException) {
          pendingInstallPath = null
          pickerError = "Android blocked access to install settings. You can still save the APK."
        }
      } else {
        viewModel.prepareInstall()
      }
    },
    onSaveApk = { build ->
      pickerError = null
      pendingBuildPath = build.path
      val filename = build.filename.ifBlank { "build.apk" }
      try {
        saveDocument.launch(
          if (filename.endsWith(".apk", ignoreCase = true)) filename else "$filename.apk"
        )
      } catch (_: ActivityNotFoundException) {
        pendingBuildPath = null
        pickerError = "No file picker is available to save the APK."
      }
    },
  )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun MainScreenContent(
  state: MainScreenUiState,
  navigationLocked: Boolean = false,
  pickerError: String? = null,
  onBack: () -> Unit = {},
  onRefresh: () -> Unit = {},
  onSignOut: () -> Unit = {},
  onSignIn: (String, String) -> Unit = { _, _ -> },
  onOpenApp: (CatalogApp) -> Unit = {},
  onOpenBuild: (CatalogBuild) -> Unit = {},
  onLoadOlder: () -> Unit = {},
  onInstallApk: (CatalogBuild) -> Unit = {},
  onSaveApk: (CatalogBuild) -> Unit = {},
) {
  var username by rememberSaveable { mutableStateOf("") }
  val app = state.app
  val build = state.build
  val signedIn = state.configured && state.signedIn
  val canGoBack = signedIn && (app != null || build != null)
  val actionsEnabled = !state.busy && !navigationLocked

  Scaffold(
    topBar = {
      ParcelAppBar(
        title = when {
          !state.configured -> "Server not configured"
          !signedIn -> "Sign in"
          build != null -> "APK details"
          app != null -> "Build history"
          else -> "Apps"
        },
        parent = if (!canGoBack) null else if (build != null) "build history" else "catalog",
        onBack = onBack,
        backEnabled = !navigationLocked,
        showCatalogActions = signedIn && !canGoBack,
        actionsEnabled = actionsEnabled,
        onRefresh = onRefresh,
        onSignOut = onSignOut,
      )
    }
  ) { innerPadding ->
    val pullState = rememberPullToRefreshState()
    Box(
      modifier = Modifier.fillMaxSize().padding(innerPadding).imePadding().pullToRefresh(
        isRefreshing = state.refreshing,
        state = pullState,
        enabled = signedIn && actionsEnabled,
        onRefresh = onRefresh,
      ),
      contentAlignment = Alignment.TopCenter,
    ) {
      val catalogScroll = key(signedIn) { rememberLazyListState() }
      val historyScroll = key(app?.path) { rememberLazyListState() }
      val detailsScroll = key(build?.path) { rememberLazyListState() }
      LazyColumn(
        modifier = Modifier.widthIn(max = 640.dp).fillMaxSize(),
        state = when {
          signedIn && build != null -> detailsScroll
          signedIn && app != null -> historyScroll
          else -> catalogScroll
        },
        contentPadding = PaddingValues(start = 20.dp, top = 20.dp, end = 20.dp, bottom = 32.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
      ) {
        state.error?.let { message -> item(key = "error") { ErrorMessage(message) } }
        when {
          !state.configured -> item(key = "not-configured") {
            ScreenHeading("PARCEL WORKSPACE", "Server not configured", mark = true)
            EmptyPanel("Connection required", "A Parcel server must be configured before you can sign in.")
          }

          !signedIn -> item(key = "sign-in") {
            if (state.busy) {
              ScreenHeading("PARCEL WORKSPACE", "Connecting…", mark = true)
            } else {
              SignInForm(username, { username = it }, onSignIn)
            }
          }

          build != null -> item(key = "details") {
            Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
              ScreenHeading("APK DETAILS", build.version, app?.name)
              ParcelPanel {
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                  DetailField("APK file", build.filename)
                  DetailField("Uploaded", uploadedDate(build.uploadedAt, includeTime = true))
                  state.details?.let { details ->
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                    DetailField("Package ID", details.packageId, monospace = true)
                    DetailField("Version code", details.build.versionCode.toString(), monospace = true)
                  }
                }
              }
              if (state.details?.downloadPath != null) {
                if (state.newerThanInstalled) UpdateBadge()
                Button(
                  modifier = Modifier.fillMaxWidth().sizeIn(minHeight = 52.dp),
                  enabled = actionsEnabled,
                  onClick = { onInstallApk(build) },
                ) {
                  ActionLabel(R.drawable.parcel_download, if (state.installing) "Downloading APK…" else "Install")
                }
                OutlinedButton(
                  modifier = Modifier.fillMaxWidth().sizeIn(minHeight = 48.dp),
                  enabled = actionsEnabled,
                  onClick = { onSaveApk(build) },
                ) {
                  Text(if (state.downloading && !state.installing) "Saving APK…" else "Save APK")
                }
                pickerError?.let { ErrorMessage(it) }
              } else if (state.busy) {
                EmptyPanel("Loading build details", "Getting package information from Parcel…")
              } else if (state.details != null) {
                EmptyPanel("Download unavailable", "The APK for this build is unavailable on the Parcel server.")
              } else {
                if (state.error == null) Text("Build details are unavailable.")
                OutlinedButton(onClick = { onOpenBuild(build) }, enabled = actionsEnabled) {
                  Text("Retry details")
                }
              }

              if (state.downloading) {
                DownloadProgress(state.downloadedBytes, state.downloadTotal, state.installing)
              } else if (state.downloadSaved) {
                Surface(
                  modifier = Modifier.fillMaxWidth().semantics { liveRegion = LiveRegionMode.Polite },
                  shape = MaterialTheme.shapes.medium,
                  color = MaterialTheme.colorScheme.tertiaryContainer,
                  contentColor = MaterialTheme.colorScheme.onTertiaryContainer,
                ) {
                  Column(Modifier.padding(12.dp)) { ActionLabel(R.drawable.parcel_check, "APK saved") }
                }
              }
            }
          }

          app != null -> {
            item(key = "app-heading") {
              ScreenHeading("BUILD HISTORY", app.name, "APK uploads, newest first.")
            }
            if (state.builds.isEmpty()) {
              item(key = "empty-builds") {
                when {
                  state.busy -> EmptyPanel("Loading builds", "Getting the latest uploads…")
                  state.error != null -> OutlinedButton(onClick = { onOpenApp(app) }) {
                    Text("Retry build history")
                  }
                  else -> EmptyPanel("No builds yet", "APKs will appear here when they’re uploaded.")
                }
              }
            }
            items(state.builds, key = { "build:${it.path}" }) { row ->
              CatalogRow(
                title = row.version,
                subtitle = "${uploadedDate(row.uploadedAt)} · ${row.filename}" +
                  if (row.downloadAvailable) "" else " · APK unavailable",
                onClick = { onOpenBuild(row) },
                enabled = actionsEnabled,
              )
            }
            if (state.nextCursor != null) {
              item(key = "older-builds") {
                OutlinedButton(onClick = onLoadOlder, enabled = actionsEnabled, modifier = Modifier.fillMaxWidth()) {
                  Text("Load older builds")
                }
              }
            }
          }

          else -> {
            item(key = "catalog-heading") {
              ScreenHeading("BUILD CATALOG", "Apps", "Choose an app to find and install a build.")
            }
            if (state.apps.isEmpty()) {
              item(key = "empty-apps") {
                if (state.busy) EmptyPanel("Loading apps", "Getting your catalog from Parcel…")
                else if (state.error == null) EmptyPanel("No apps yet", "Apps added to Parcel will appear here.")
              }
            }
            items(state.apps, key = { "app:${it.path}" }) { row ->
              CatalogRow(title = row.name, subtitle = null, onClick = { onOpenApp(row) }, enabled = actionsEnabled)
            }
          }
        }
      }
      if (state.configured && state.busy && !state.downloading && !state.refreshing) {
        LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
      }
      if (signedIn) {
        PullToRefreshDefaults.Indicator(state = pullState, isRefreshing = state.refreshing)
      }
    }
  }
}

@Composable
@OptIn(ExperimentalMaterial3Api::class)
private fun SignInForm(
  username: String,
  onUsernameChange: (String) -> Unit,
  onSignIn: (String, String) -> Unit
) {
  val password = remember { TextFieldState() }
  val focusManager = LocalFocusManager.current
  val canSubmit = username.isNotBlank() && password.text.isNotEmpty()
  val submit: () -> Unit = {
    if (username.isNotBlank() && password.text.isNotEmpty()) {
      val enteredPassword = password.text.toString()
      password.edit { replace(0, length, "") }
      focusManager.clearFocus()
      onSignIn(username.trim(), enteredPassword)
    }
  }

  Column(verticalArrangement = Arrangement.spacedBy(18.dp)) {
    ScreenHeading("PARCEL WORKSPACE", "Sign in", "Find and install builds shared by your team.", mark = true)
    ParcelPanel {
      Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
        OutlinedTextField(
          value = username,
          onValueChange = onUsernameChange,
          label = { Text("Username") },
          singleLine = true,
          keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next),
          modifier = Modifier.fillMaxWidth(),
          shape = MaterialTheme.shapes.medium,
        )
        OutlinedSecureTextField(
          state = password,
          label = { Text("Password") },
          textObfuscationMode = TextObfuscationMode.Hidden,
          keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
          onKeyboardAction = { submit() },
          modifier = Modifier.fillMaxWidth(),
          shape = MaterialTheme.shapes.medium,
        )
        Button(onClick = submit, enabled = canSubmit, modifier = Modifier.fillMaxWidth().sizeIn(minHeight = 52.dp)) {
          Text("Sign in")
        }
      }
    }
  }
}

@Composable
private fun UpdateBadge() {
  Surface(
    shape = MaterialTheme.shapes.small,
    color = MaterialTheme.colorScheme.tertiaryContainer,
    contentColor = MaterialTheme.colorScheme.onTertiaryContainer,
  ) {
    Text(
      "Newer than installed",
      modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
      style = MaterialTheme.typography.labelLarge,
    )
  }
}

@Composable
private fun DetailField(label: String, value: String, monospace: Boolean = false) {
  Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
    Text(label, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    Text(value, style = MaterialTheme.typography.bodyMedium, fontFamily = if (monospace) FontFamily.Monospace else null)
  }
}

@Composable
private fun DownloadProgress(bytes: Long, total: Long?, installing: Boolean) {
  val context = LocalContext.current
  val transferred = bytes.coerceAtLeast(0L)
  Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
    val action = if (installing) "Downloaded" else "Written"
    val transferredText = Formatter.formatFileSize(context, transferred)
    if (total != null && total > 0) {
      val fraction = (transferred.toDouble() / total).toFloat().coerceIn(0f, 1f)
      LinearProgressIndicator(progress = { fraction }, modifier = Modifier.fillMaxWidth())
      Text("$action $transferredText of ${Formatter.formatFileSize(context, total)}")
    } else {
      LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
      Text("$action $transferredText so far")
    }
  }
}

@Composable
private fun ErrorMessage(message: String) {
  Surface(
    modifier = Modifier.fillMaxWidth().semantics { liveRegion = LiveRegionMode.Polite },
    shape = MaterialTheme.shapes.medium,
    color = MaterialTheme.colorScheme.errorContainer,
    contentColor = MaterialTheme.colorScheme.onErrorContainer
  ) {
    Text(message, modifier = Modifier.padding(12.dp), style = MaterialTheme.typography.bodyMedium)
  }
}
