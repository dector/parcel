package space.dector.parcel.ui.main

import android.content.ActivityNotFoundException
import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import androidx.core.net.toUri
import android.text.format.Formatter
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.TextObfuscationMode
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedSecureTextField
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import space.dector.parcel.R
import space.dector.parcel.data.CatalogBuild

private const val ApkMimeType = "application/vnd.android.package-archive"

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MainScreen(viewModel: MainScreenViewModel) {
  val context = LocalContext.current
  val state by viewModel.uiState.collectAsStateWithLifecycle()
  var username by rememberSaveable { mutableStateOf("") }
  var pendingBuildPath by rememberSaveable { mutableStateOf<String?>(null) }
  var pendingInstallPath by rememberSaveable { mutableStateOf<String?>(null) }
  val app = state.app
  val build = state.build
  val signedIn = state.configured && state.signedIn
  val canGoBack = signedIn && (app != null || build != null)
  val navigationLocked = state.downloading || state.installApk != null ||
    pendingBuildPath != null || pendingInstallPath != null
  val actionsEnabled = !state.busy && !navigationLocked
  var pickerError by remember(build?.path) { mutableStateOf<String?>(null) }

  val saveDocument = rememberLauncherForActivityResult(
    ActivityResultContracts.CreateDocument(ApkMimeType)
  ) { uri ->
    val path = pendingBuildPath
    pendingBuildPath = null
    val current = viewModel.uiState.value
    if (uri != null && path != null && current.configured && current.signedIn &&
      current.build?.path == path && current.details != null && !current.downloading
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
    if (path != null && current.signedIn && current.build?.path == path && current.details != null) {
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

  Scaffold(
    topBar = {
      TopAppBar(
        title = {
          Text(
            when {
              !signedIn -> stringResource(R.string.app_name)
              build != null -> "Build details"
              app != null -> "Build history"
              else -> "Apps"
            }
          )
        },
        navigationIcon = {
          if (canGoBack) {
            TextButton(onClick = viewModel::back, enabled = !navigationLocked) { Text("Back") }
          }
        },
        actions = {
          if (signedIn && !canGoBack) {
            TextButton(onClick = viewModel::refresh, enabled = actionsEnabled) { Text("Refresh") }
            TextButton(onClick = viewModel::signOut, enabled = actionsEnabled) { Text("Sign out") }
          }
        }
      )
    }
  ) { innerPadding ->
    Column(Modifier.fillMaxSize().padding(innerPadding).imePadding()) {
      if (state.configured && state.busy && !state.downloading) {
        LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
      }

      val catalogScroll = key(signedIn) { rememberLazyListState() }
      val historyScroll = key(app?.path) { rememberLazyListState() }
      val detailsScroll = key(build?.path) { rememberLazyListState() }
      LazyColumn(
        modifier = Modifier.fillMaxSize(),
        state = when {
          signedIn && build != null -> detailsScroll
          signedIn && app != null -> historyScroll
          else -> catalogScroll
        },
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)
      ) {
        state.error?.let { message -> item(key = "error") { ErrorMessage(message) } }
        when {
          !state.configured -> item(key = "not-configured") {
            Text("Parcel is not configured.", style = MaterialTheme.typography.titleLarge)
            Text("A server must be configured before you can sign in.")
          }

          !signedIn -> item(key = "sign-in") {
            if (state.busy) {
              Text("Connecting to Parcel…")
            } else {
              SignInForm(username, { username = it }, viewModel::signIn)
            }
          }

          build != null -> item(key = "details") {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
              BuildSummary(build)
              val details = state.details
              if (details != null) {
                DetailField("Package ID", details.packageId)
                details.versionCode?.let { DetailField("Version code", it.toString()) }
                if (state.newerThanInstalled) {
                  Surface(
                    shape = MaterialTheme.shapes.small,
                    color = MaterialTheme.colorScheme.secondaryContainer,
                    contentColor = MaterialTheme.colorScheme.onSecondaryContainer
                  ) {
                    Text(
                      "Newer than installed",
                      modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
                      style = MaterialTheme.typography.labelLarge
                    )
                  }
                }
                Button(
                  enabled = actionsEnabled,
                  onClick = {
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
                  }
                ) {
                  Text(if (state.installing) "Downloading APK…" else "Install")
                }
                OutlinedButton(
                  enabled = actionsEnabled,
                  onClick = {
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
                  }
                ) {
                  Text(if (state.downloading && !state.installing) "Saving APK…" else "Save APK")
                }
                pickerError?.let { ErrorMessage(it) }
              } else if (state.busy) {
                Text("Loading build details…")
              } else {
                if (state.error == null) Text("Build details are unavailable.")
                OutlinedButton(onClick = { viewModel.openBuild(build) }, enabled = actionsEnabled) {
                  Text("Retry details")
                }
              }

              if (state.downloading) {
                DownloadProgress(state.downloadedBytes, state.downloadTotal, state.installing)
              } else if (state.downloadSaved) {
                Text(
                  "APK saved.",
                  modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                  color = MaterialTheme.colorScheme.primary
                )
              }
            }
          }

          app != null -> {
            item(key = "app-heading") {
              Text(app.name, style = MaterialTheme.typography.headlineSmall)
            }
            if (state.builds.isEmpty()) {
              item(key = "empty-builds") {
                when {
                  state.busy -> Text("Loading builds…")
                  state.error != null -> OutlinedButton(onClick = { viewModel.openApp(app) }) {
                    Text("Retry build history")
                  }
                  else -> Text("No builds are available for this app.")
                }
              }
            }
            items(state.builds, key = { "build:${it.path}" }) { row ->
              Card(
                onClick = { viewModel.openBuild(row) },
                enabled = actionsEnabled,
                modifier = Modifier.fillMaxWidth()
              ) {
                Column(Modifier.padding(16.dp)) { BuildSummary(row) }
              }
            }
            if (state.nextPath != null) {
              item(key = "older-builds") {
                OutlinedButton(onClick = viewModel::loadOlder, enabled = actionsEnabled) {
                  Text("Load older builds")
                }
              }
            }
          }

          else -> {
            if (state.apps.isEmpty()) {
              item(key = "empty-apps") {
                if (state.busy) Text("Loading apps…")
                else if (state.error == null) Text("No apps are available.")
              }
            }
            items(state.apps, key = { "app:${it.path}" }) { row ->
              Card(
                onClick = { viewModel.openApp(row) },
                enabled = actionsEnabled,
                modifier = Modifier.fillMaxWidth()
              ) {
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                  Text(row.name, style = MaterialTheme.typography.titleMedium)
                  Text("View builds", style = MaterialTheme.typography.bodyMedium)
                }
              }
            }
          }
        }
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

  Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
    Text("Sign in", style = MaterialTheme.typography.headlineSmall)
    Text("Sign in to browse apps and save builds.")
    OutlinedTextField(
      value = username,
      onValueChange = onUsernameChange,
      label = { Text("Username") },
      singleLine = true,
      keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next),
      modifier = Modifier.fillMaxWidth()
    )
    OutlinedSecureTextField(
      state = password,
      label = { Text("Password") },
      textObfuscationMode = TextObfuscationMode.Hidden,
      keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
      onKeyboardAction = { submit() },
      modifier = Modifier.fillMaxWidth()
    )
    Button(onClick = submit, enabled = canSubmit) { Text("Sign in") }
  }
}

@Composable
private fun BuildSummary(build: CatalogBuild) {
  Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
    Text(build.filename, style = MaterialTheme.typography.titleMedium)
    if (build.version.isNotBlank()) Text("Version ${build.version}")
    if (build.uploadedAt.isNotBlank()) {
      Text("Uploaded ${build.uploadedAt}", style = MaterialTheme.typography.bodyMedium)
    }
  }
}

@Composable
private fun DetailField(label: String, value: String) {
  Column {
    Text(label, style = MaterialTheme.typography.labelLarge)
    Text(value, style = MaterialTheme.typography.bodyLarge)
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
